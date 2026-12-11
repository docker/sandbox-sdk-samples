package parley

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// Moderator is the speaker name of the human.
const Moderator = "Moderator"

type Message struct {
	ID      int       `json:"id"`
	Speaker string    `json:"speaker"`
	Seat    int       `json:"seat"` // 0 or 1 for an agent, -1 for the moderator or the system
	Text    string    `json:"text"`
	At      time.Time `json:"at"`
	Seconds float64   `json:"seconds,omitempty"` // how long the agent took
}

// Phase is where a conversation stands.
type Phase string

const (
	PhaseIdle     Phase = "idle"     // not started
	PhaseRunning  Phase = "running"  // an agent is taking its turn, or will
	PhasePaused   Phase = "paused"   // waits for Resume after the current turn
	PhaseFinished Phase = "finished" // ended on its own: turns used up, or agreement
	PhaseStopped  Phase = "stopped"  // ended by Stop or an error
)

type State struct {
	Phase    Phase  `json:"phase"`
	Turn     int    `json:"turn"`
	MaxTurns int    `json:"max_turns"`
	Speaker  int    `json:"speaker"` // seat whose turn it is, -1 when none
	Step     string `json:"step"`    // "thinking", "syncing" or ""
	Reason   string `json:"reason,omitempty"`
}

// Sink receives a conversation's events. Calls come from the conversation's
// goroutine, in order.
type Sink interface {
	Message(Message)
	Activity(seat int, line string)
	State(State)
}

// Speaker is an agent taking part: an Agent in a sandbox, or a fake in tests.
type Speaker interface {
	Name() string
	// Say answers prompt; what it reports while working goes to activity.
	Say(ctx context.Context, prompt string, activity func(line string)) (string, error)
	ResetWorkspace(ctx context.Context) error
}

// Mirror copies the workspace of the speaker in seat from over the one in
// seat to.
type Mirror func(ctx context.Context, from, to int) error

type Config struct {
	Scenario     string    `json:"scenario"`
	Topic        string    `json:"topic"`
	Turns        int       `json:"turns"`
	First        int       `json:"first"` // seat that speaks first
	CustomBriefs [2]string `json:"custom_briefs"`
}

// Conversation is one conversation between the two agents.
type Conversation struct {
	cfg      Config
	scenario Scenario
	agents   [2]Speaker
	mirror   Mirror
	sink     Sink

	mu         sync.Mutex
	transcript []Message
	state      State
	resume     chan struct{} // closed to let a paused conversation go on
	cancel     context.CancelFunc
	nextID     int
}

// NewConversation prepares a conversation; mirror is used by scenarios
// with a shared workspace.
func NewConversation(cfg Config, agents [2]Speaker, mirror Mirror, sink Sink) (*Conversation, error) {
	s, ok := ScenarioByID(cfg.Scenario)
	if !ok {
		return nil, fmt.Errorf("unknown scenario %q", cfg.Scenario)
	}
	if strings.TrimSpace(cfg.Topic) == "" {
		return nil, fmt.Errorf("%s is empty", strings.ToLower(s.TopicLabel))
	}
	if cfg.Turns <= 0 {
		cfg.Turns = s.DefaultTurns
	}
	cfg.First &= 1
	if s.Shared && mirror == nil {
		return nil, errors.New("a shared workspace needs a mirror")
	}
	c := &Conversation{cfg: cfg, scenario: s, agents: agents, mirror: mirror, sink: sink,
		state: State{Phase: PhaseIdle, MaxTurns: cfg.Turns, Speaker: -1}}
	return c, nil
}

func (c *Conversation) names() [2]string { return [2]string{c.agents[0].Name(), c.agents[1].Name()} }

// Run plays the conversation until it finishes or is stopped. The topic
// opens it as the moderator's first message. Run again after it ended (with
// Extend) to go on.
func (c *Conversation) Run(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	c.mu.Lock()
	if c.state.Phase == PhaseRunning || c.state.Phase == PhasePaused {
		c.mu.Unlock()
		cancel()
		return
	}
	c.cancel = cancel
	first := len(c.transcript) == 0
	c.mu.Unlock()
	defer cancel()

	if first {
		if c.scenario.Shared {
			c.setStep(-1, "syncing")
			for _, a := range c.agents {
				if err := a.ResetWorkspace(ctx); err != nil {
					c.end(PhaseStopped, "could not empty the workspaces: "+err.Error())
					return
				}
			}
		}
		c.add(Message{Speaker: Moderator, Seat: -1, Text: c.cfg.Topic})
	}
	c.update(func(s *State) { s.Phase, s.Reason = PhaseRunning, "" })

	for {
		if !c.waitWhilePaused(ctx) {
			c.end(PhaseStopped, "stopped by the moderator")
			return
		}
		c.mu.Lock()
		turn, max := c.state.Turn, c.state.MaxTurns
		c.mu.Unlock()
		if turn >= max {
			c.end(PhaseFinished, fmt.Sprintf("all %d turns taken", max))
			return
		}
		seat := (c.cfg.First + turn) & 1
		if err := c.takeTurn(ctx, seat, turn == max-1); err != nil {
			if ctx.Err() != nil {
				c.end(PhaseStopped, "stopped by the moderator")
			} else {
				c.add(Message{Speaker: "System", Seat: -1, Text: err.Error()})
				c.end(PhaseStopped, err.Error())
			}
			return
		}
		c.update(func(s *State) { s.Turn++ })
		if c.scenario.EndsOnAgreement && c.agreed() {
			c.end(PhaseFinished, "both agents consider the task done")
			return
		}
	}
}

func (c *Conversation) takeTurn(ctx context.Context, seat int, last bool) error {
	speaker, other := c.agents[seat], c.agents[1-seat]
	c.setStep(seat, "thinking")
	prompt := Prompt(c.scenario, seat, c.names(), c.cfg.Topic, c.cfg.CustomBriefs, c.Transcript(), last)
	// The conversation narrates each turn in the speaker's feed: some agent
	// CLIs report nothing while they work.
	c.sink.Activity(seat, fmt.Sprintf("▸ turn %d: prompt sent (%s)", c.State().Turn+1, size(len(prompt))))
	start := time.Now()
	answer, err := speaker.Say(ctx, prompt, func(line string) { c.sink.Activity(seat, line) })
	if err != nil {
		return err
	}
	took := time.Since(start)
	c.sink.Activity(seat, fmt.Sprintf("▸ answered in %.1fs (%s)", took.Seconds(), size(len(answer))))
	c.add(Message{Speaker: speaker.Name(), Seat: seat, Text: answer, Seconds: took.Seconds()})
	if c.scenario.Shared {
		c.setStep(seat, "syncing")
		start = time.Now()
		if err := c.mirror(ctx, seat, 1-seat); err != nil {
			return fmt.Errorf("copy %s's workspace to %s: %w", speaker.Name(), other.Name(), err)
		}
		c.sink.Activity(seat, fmt.Sprintf("▸ workspace copied to %s in %.1fs", other.Name(), time.Since(start).Seconds()))
		c.sink.Activity(1-seat, fmt.Sprintf("▸ workspace replaced by %s's", speaker.Name()))
	}
	return nil
}

// agreed reports whether the last two messages are from both agents and
// both say DONE.
func (c *Conversation) agreed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	var agents []Message
	for i := len(c.transcript) - 1; i >= 0 && len(agents) < 2; i-- {
		if m := c.transcript[i]; m.Seat >= 0 {
			agents = append(agents, m)
		} else if m.Speaker == Moderator {
			return false // the moderator spoke since: they have not agreed on that
		}
	}
	return len(agents) == 2 && agents[0].Seat != agents[1].Seat && saysDone(agents[0].Text) && saysDone(agents[1].Text)
}

// Interject adds a moderator message, read by the next agent to speak.
func (c *Conversation) Interject(text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return errors.New("empty message")
	}
	c.add(Message{Speaker: Moderator, Seat: -1, Text: text})
	return nil
}

// Extend allows more turns, to go on after the conversation finished.
func (c *Conversation) Extend(turns int) {
	c.update(func(s *State) { s.MaxTurns = max(s.MaxTurns, s.Turn) + turns })
}

// Pause lets the current turn finish, then waits for Resume.
func (c *Conversation) Pause() {
	c.mu.Lock()
	if c.state.Phase != PhaseRunning {
		c.mu.Unlock()
		return
	}
	c.resume = make(chan struct{})
	c.mu.Unlock()
	c.update(func(s *State) { s.Phase = PhasePaused })
}

func (c *Conversation) Resume() {
	c.mu.Lock()
	if c.state.Phase != PhasePaused || c.resume == nil {
		c.mu.Unlock()
		return
	}
	close(c.resume)
	c.resume = nil
	c.mu.Unlock()
	c.update(func(s *State) { s.Phase = PhaseRunning })
}

// Stop ends the conversation now: the agent speaking is interrupted.
func (c *Conversation) Stop() {
	c.mu.Lock()
	cancel := c.cancel
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (c *Conversation) waitWhilePaused(ctx context.Context) bool {
	c.mu.Lock()
	resume := c.resume
	c.mu.Unlock()
	if resume == nil {
		return ctx.Err() == nil
	}
	c.setStep(-1, "")
	select {
	case <-resume:
		return true
	case <-ctx.Done():
		return false
	}
}

func (c *Conversation) Transcript() []Message {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]Message(nil), c.transcript...)
}

func (c *Conversation) State() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

// Markdown renders the transcript for export.
func (c *Conversation) Markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s: %s and %s\n\n", c.scenario.Title, c.agents[0].Name(), c.agents[1].Name())
	for _, m := range c.Transcript() {
		fmt.Fprintf(&b, "**%s** (%s)\n\n%s\n\n---\n\n", m.Speaker, m.At.Format("15:04:05"), m.Text)
	}
	return b.String()
}

func size(n int) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f KB", float64(n)/1024)
}

func (c *Conversation) add(m Message) {
	c.mu.Lock()
	c.nextID++
	m.ID, m.At = c.nextID, time.Now()
	m.Text = strings.ReplaceAll(m.Text, "\x00", "") // a prompt cannot carry NUL bytes
	c.transcript = append(c.transcript, m)
	c.mu.Unlock()
	c.sink.Message(m)
}

func (c *Conversation) setStep(seat int, step string) {
	c.update(func(s *State) { s.Speaker, s.Step = seat, step })
}

func (c *Conversation) end(phase Phase, reason string) {
	c.mu.Lock()
	c.resume = nil
	c.mu.Unlock()
	c.update(func(s *State) { s.Phase, s.Reason, s.Speaker, s.Step = phase, reason, -1, "" })
}

func (c *Conversation) update(fn func(*State)) {
	c.mu.Lock()
	fn(&c.state)
	st := c.state
	c.mu.Unlock()
	c.sink.State(st)
}
