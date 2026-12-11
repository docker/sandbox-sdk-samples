package arena

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	sandbox "github.com/docker/sandbox-sdk/go"
)

// Phase is where a lane is in its race.
type Phase string

const (
	PhaseQueued       Phase = "queued"
	PhaseProvisioning Phase = "provisioning"
	PhasePreparing    Phase = "preparing"
	PhaseRunning      Phase = "running"
	PhaseVerifying    Phase = "verifying"
	PhaseCollecting   Phase = "collecting"
	PhaseDone         Phase = "done"
	PhaseFailed       Phase = "failed"
	PhaseStopped      Phase = "stopped"
)

const (
	maxEventsPerLane = 3000
	maxRawLogLines   = 3000
	maxPatchBytes    = 1 << 20
	repoDir          = "/project" // where the github-clone kit clones
	workspaceDir     = "/home/agent/workspace"
)

// Paths an agent may create that are not part of its solution.
var excludedFromDiff = []string{"node_modules/", "__pycache__/", ".venv/", "venv/", ".pytest_cache/", "*.pyc", ".mypy_cache/", ".ruff_cache/", "target/", "dist/", ".cache/"}

// LaneView is the state of a lane shown to a person.
type LaneView struct {
	ID              string        `json:"id"`
	Agent           Agent         `json:"agent"`
	Phase           Phase         `json:"phase"`
	SandboxID       string        `json:"sandboxId,omitempty"`
	OperationID     string        `json:"operationId,omitempty"`
	OperationStatus string        `json:"operationStatus,omitempty"`
	ProcessID       string        `json:"processId,omitempty"`
	WorkDir         string        `json:"workDir,omitempty"`
	StartedAt       time.Time     `json:"startedAt"`
	AgentStartedAt  *time.Time    `json:"agentStartedAt,omitempty"`
	AgentEndedAt    *time.Time    `json:"agentEndedAt,omitempty"`
	FinishedAt      *time.Time    `json:"finishedAt,omitempty"`
	ExitCode        *int          `json:"exitCode,omitempty"`
	Error           string        `json:"error,omitempty"`
	Stats           Stats         `json:"stats"`
	Summary         string        `json:"summary,omitempty"`
	Verify          *VerifyResult `json:"verify,omitempty"`
	Diff            *DiffSummary  `json:"diff,omitempty"`
	Score           *Score        `json:"score,omitempty"`
}

// VerifyResult is the outcome of the race's verification command in one lane.
type VerifyResult struct {
	Command    string `json:"command"`
	ExitCode   int    `json:"exitCode"`
	Passed     bool   `json:"passed"`
	Output     string `json:"output"`
	DurationMS int64  `json:"durationMs"`
}

// DiffSummary is what a lane changed, per file; the patch itself is read separately.
type DiffSummary struct {
	Files   []DiffFile `json:"files"`
	Added   int        `json:"added"`
	Removed int        `json:"removed"`
}

// DiffFile is one changed file of a diff.
type DiffFile struct {
	Path    string `json:"path"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
	Binary  bool   `json:"binary"`
}

// lane runs one agent of a race in its own sandbox.
type lane struct {
	agent  Agent
	race   *Race
	notify func(LaneView)
	emit   func(Event)

	mu      sync.Mutex
	view    LaneView
	events  []Event
	rawLog  []string
	patch   string
	process *sandbox.Process
	stopped bool
}

func newLane(r *Race, agent Agent) *lane {
	return &lane{agent: agent, race: r, view: LaneView{ID: agent.ID, Agent: agent, Phase: PhaseQueued, StartedAt: time.Now()}}
}

func (l *lane) snapshot() LaneView {
	l.mu.Lock()
	defer l.mu.Unlock()
	v := l.view
	v.Stats.FilesTouched = append([]string(nil), v.Stats.FilesTouched...)
	return v
}

// update changes the view under the lock and publishes the result.
func (l *lane) update(change func(v *LaneView)) {
	l.mu.Lock()
	change(&l.view)
	l.mu.Unlock()
	l.notify(l.snapshot())
}

func (l *lane) setPhase(p Phase) { l.update(func(v *LaneView) { v.Phase = p }) }

func (l *lane) fail(phase Phase, err error) {
	now := time.Now()
	l.update(func(v *LaneView) {
		v.Phase, v.Error, v.FinishedAt = phase, describeError(err), &now
	})
}

func (l *lane) record(e Event) {
	l.mu.Lock()
	if len(l.events) < maxEventsPerLane {
		l.events = append(l.events, e)
	}
	l.view.Stats.Apply(e)
	l.mu.Unlock()
	l.emit(e)
}

func (l *lane) log(line string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.rawLog) >= maxRawLogLines {
		l.rawLog = l.rawLog[1:]
	}
	l.rawLog = append(l.rawLog, line)
}

// run takes the lane from nothing to a judged-ready result. It returns once the lane is terminal.
func (l *lane) run(ctx context.Context) {
	box, err := l.provision(ctx)
	if err != nil {
		l.fail(l.endPhase(ctx), fmt.Errorf("create sandbox: %w", err))
		return
	}
	baseline, err := l.prepare(ctx, box)
	if err != nil {
		l.fail(l.endPhase(ctx), fmt.Errorf("prepare workspace: %w", err))
		return
	}
	agentErr := l.runAgent(ctx, box)
	if ctx.Err() != nil {
		l.fail(PhaseStopped, errors.New("race cancelled"))
		return
	}
	if l.race.cfg.Verify != "" {
		l.setPhase(PhaseVerifying)
		l.verify(ctx, box)
	}
	l.setPhase(PhaseCollecting)
	if err := l.collect(ctx, box, baseline); err != nil {
		l.fail(l.endPhase(ctx), fmt.Errorf("collect diff: %w", err))
		return
	}
	now, stopped := time.Now(), l.wasStopped()
	l.update(func(v *LaneView) {
		v.FinishedAt = &now
		switch {
		case stopped:
			v.Phase = PhaseStopped
		case agentErr != nil:
			v.Phase, v.Error = PhaseFailed, describeError(agentErr)
		default:
			v.Phase = PhaseDone
		}
	})
}

func (l *lane) endPhase(ctx context.Context) Phase {
	if ctx.Err() != nil || l.wasStopped() {
		return PhaseStopped
	}
	return PhaseFailed
}

func (l *lane) wasStopped() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.stopped
}

// stop ends the agent early: an interrupt, then a kill if it is still running after a grace period.
// The lane goes on to verify and collect what the agent did, so a stopped agent is still judged.
func (l *lane) stop(ctx context.Context) error {
	l.mu.Lock()
	l.stopped = true
	process := l.process
	l.mu.Unlock()
	if process == nil {
		return errors.New("the agent has not started")
	}
	if err := process.Signal(ctx, sandbox.SignalInt); err != nil {
		return err
	}
	go func() {
		time.Sleep(5 * time.Second)
		killCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if process.Refresh(killCtx) == nil && process.Status() == sandbox.ProcessStatusRunning {
			_ = process.Signal(killCtx, sandbox.SignalKill)
		}
	}()
	return nil
}

func (l *lane) eventsCopy() []Event {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]Event(nil), l.events...)
}

func (l *lane) rawLogText() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.rawLog, "\n")
}

func (l *lane) patchText() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.patch
}
