package arena

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	sandbox "github.com/docker/sandbox-sdk/go"
)

// Config is what a race is about and who runs in it.
type Config struct {
	Task     string   `json:"task"`
	Repo     string   `json:"repo"`   // optional GitHub repository, owner/name
	Verify   string   `json:"verify"` // optional command whose exit code says whether a solution works
	AgentIDs []string `json:"agentIds"`

	AgentTimeout   time.Duration `json:"-"`
	SandboxTimeout time.Duration `json:"-"`
}

func (c *Config) normalize() error {
	c.Task, c.Repo, c.Verify = strings.TrimSpace(c.Task), strings.TrimSpace(c.Repo), strings.TrimSpace(c.Verify)
	c.Repo = strings.TrimSuffix(strings.TrimPrefix(c.Repo, "https://github.com/"), ".git")
	switch {
	case c.Task == "":
		return errors.New("describe the challenge")
	case len(c.AgentIDs) == 0:
		return errors.New("pick at least one contestant")
	case c.Repo != "" && strings.Count(c.Repo, "/") != 1:
		return fmt.Errorf("repository %q should look like owner/name", c.Repo)
	}
	for _, id := range c.AgentIDs {
		if _, ok := AgentByID(id); !ok {
			return fmt.Errorf("unknown agent %q", id)
		}
	}
	if c.AgentTimeout == 0 {
		c.AgentTimeout = 30 * time.Minute
	}
	if c.SandboxTimeout == 0 {
		c.SandboxTimeout = 2 * time.Hour
	}
	return nil
}

// RacePhase is where the whole race is.
type RacePhase string

const (
	RaceRacing    RacePhase = "racing"
	RaceJudging   RacePhase = "judging"
	RaceFinished  RacePhase = "finished"
	RaceCancelled RacePhase = "cancelled"
)

// RaceView is the state of a race shown to a person.
type RaceView struct {
	ID         string     `json:"id"`
	Config     Config     `json:"config"`
	Phase      RacePhase  `json:"phase"`
	StartedAt  time.Time  `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
	Lanes      []LaneView `json:"lanes"`
	JudgeName  string     `json:"judgeName"`
	JudgeText  string     `json:"judgeText"`
	Verdict    *Verdict   `json:"verdict,omitempty"`
	JudgeError string     `json:"judgeError,omitempty"`
}

// Observer receives a race's changes as they happen. Calls come from many goroutines.
type Observer interface {
	RaceChanged(RaceView)
	LaneChanged(LaneView)
	LaneEvent(laneID string, e Event)
	JudgeText(delta string)
}

// Race runs agents side by side on one task, each in its own sandbox, then has them judged.
type Race struct {
	id     string
	cfg    Config
	client *sandbox.Client
	judge  Judge
	obs    Observer
	lanes  []*lane

	mu         sync.Mutex
	phase      RacePhase
	startedAt  time.Time
	finishedAt *time.Time
	judgeText  strings.Builder
	verdict    *Verdict
	judgeErr   string
	sandboxes  []string
}

// NewRace validates the config and lays out one lane per agent; nothing runs until Run.
func NewRace(client *sandbox.Client, judge Judge, obs Observer, cfg Config) (*Race, error) {
	if err := cfg.normalize(); err != nil {
		return nil, err
	}
	r := &Race{id: newRaceID(), cfg: cfg, client: client, judge: judge, obs: obs, phase: RaceRacing, startedAt: time.Now()}
	for _, id := range cfg.AgentIDs {
		agent, _ := AgentByID(id)
		l := newLane(r, agent)
		l.notify = obs.LaneChanged
		l.emit = func(e Event) { obs.LaneEvent(agent.ID, e) }
		r.lanes = append(r.lanes, l)
	}
	return r, nil
}

func newRaceID() string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// ID names the race; its sandboxes carry it.
func (r *Race) ID() string { return r.id }

// Run races every lane to the end, then judges them. It returns when the race is over.
func (r *Race) Run(ctx context.Context) {
	r.obs.RaceChanged(r.View())
	var wg sync.WaitGroup
	for _, l := range r.lanes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			l.run(ctx)
		}()
	}
	wg.Wait()

	if ctx.Err() != nil {
		r.finish(RaceCancelled)
		return
	}
	r.setPhase(RaceJudging)
	verdict, err := r.judge.Judge(ctx, r.brief(), func(delta string) {
		r.mu.Lock()
		r.judgeText.WriteString(delta)
		r.mu.Unlock()
		r.obs.JudgeText(delta)
	})
	r.mu.Lock()
	if err != nil {
		r.judgeErr = describeError(err)
	} else {
		r.verdict = &verdict
	}
	r.mu.Unlock()
	if err == nil {
		for _, l := range r.lanes {
			if score, ok := verdict.scoreOf(l.agent.ID); ok {
				l.update(func(v *LaneView) { v.Score = &score })
			}
		}
	}
	r.finish(RaceFinished)
}

func (r *Race) setPhase(p RacePhase) {
	r.mu.Lock()
	r.phase = p
	r.mu.Unlock()
	r.obs.RaceChanged(r.View())
}

func (r *Race) finish(p RacePhase) {
	now := time.Now()
	r.mu.Lock()
	r.phase, r.finishedAt = p, &now
	r.mu.Unlock()
	r.obs.RaceChanged(r.View())
}

// View is a consistent copy of the race and its lanes.
func (r *Race) View() RaceView {
	r.mu.Lock()
	v := RaceView{
		ID: r.id, Config: r.cfg, Phase: r.phase, StartedAt: r.startedAt, FinishedAt: r.finishedAt,
		JudgeName: r.judge.Name(), JudgeText: r.judgeText.String(), Verdict: r.verdict, JudgeError: r.judgeErr,
	}
	r.mu.Unlock()
	for _, l := range r.lanes {
		v.Lanes = append(v.Lanes, l.snapshot())
	}
	return v
}

// StopLane calls time on one agent; its work so far is still verified and judged.
func (r *Race) StopLane(ctx context.Context, laneID string) error {
	l, err := r.lane(laneID)
	if err != nil {
		return err
	}
	return l.stop(ctx)
}

// Events are the events a lane recorded so far.
func (r *Race) Events(laneID string) ([]Event, error) {
	l, err := r.lane(laneID)
	if err != nil {
		return nil, err
	}
	return l.eventsCopy(), nil
}

// RawLog is what a lane's agent printed that was not an event.
func (r *Race) RawLog(laneID string) (string, error) {
	l, err := r.lane(laneID)
	if err != nil {
		return "", err
	}
	return l.rawLogText(), nil
}

// Patch is the diff a lane's agent produced, once collected.
func (r *Race) Patch(laneID string) (string, error) {
	l, err := r.lane(laneID)
	if err != nil {
		return "", err
	}
	return l.patchText(), nil
}

// Sandboxes are the ids of every sandbox the race created.
func (r *Race) Sandboxes() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.sandboxes...)
}

func (r *Race) lane(id string) (*lane, error) {
	for _, l := range r.lanes {
		if l.agent.ID == id {
			return l, nil
		}
	}
	return nil, fmt.Errorf("no lane %q in race %s", id, r.id)
}

func (r *Race) track(sandboxID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sandboxes = append(r.sandboxes, sandboxID)
}

// AppName labels everything the arena creates, so `reap -label sdk-examples/app=arena` cleans up after it.
const AppName = "arena"

// SandboxPrefix starts the display name of every sandbox the arena creates.
const SandboxPrefix = AppName + "-"

func (r *Race) sandboxName(a Agent) string { return SandboxPrefix + r.id + "-" + a.ID }

// brief is what the judge reads about each lane.
func (r *Race) brief() Brief {
	b := Brief{Task: r.cfg.Task, Verify: r.cfg.Verify, Repo: r.cfg.Repo}
	for _, l := range r.lanes {
		v := l.snapshot()
		entry := Entry{LaneID: v.ID, Agent: v.Agent.Name, Model: v.Agent.Model, Phase: v.Phase, Error: v.Error, Summary: v.Summary, Stats: v.Stats, Verify: v.Verify, Diff: v.Diff, Patch: l.patchText()}
		if v.AgentStartedAt != nil && v.AgentEndedAt != nil {
			entry.Duration = v.AgentEndedAt.Sub(*v.AgentStartedAt)
		}
		b.Entries = append(b.Entries, entry)
	}
	return b
}
