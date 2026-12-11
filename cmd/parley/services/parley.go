// Package services is Parley's backend: the Wails service the frontend
// calls, over the conversation logic of internal/parley.
package services

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"time"

	sandbox "github.com/docker/sandbox-sdk/go"
	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/docker/sandbox-sdk-samples/internal/cli"
	"github.com/docker/sandbox-sdk-samples/internal/parley"
	"github.com/docker/sandbox-sdk-samples/internal/remote"
	"github.com/docker/sandbox-sdk-samples/internal/sbx"
)

const (
	EventAgents   = "parley:agents"
	EventMessage  = "parley:message"
	EventActivity = "parley:activity"
	EventState    = "parley:state"

	sandboxTimeout = 2 * time.Hour
)

type AgentState struct {
	Seat       int    `json:"seat"`
	Name       string `json:"name"`
	Kit        string `json:"kit"`
	Status     string `json:"status"` // "provisioning", "ready" or "failed"
	SandboxID  string `json:"sandbox_id,omitempty"`
	Credential string `json:"credential,omitempty"`
	Error      string `json:"error,omitempty"`
}

type Activity struct {
	Seat int    `json:"seat"`
	Line string `json:"line"`
}

func init() {
	application.RegisterEvent[[]AgentState](EventAgents)
	application.RegisterEvent[parley.Message](EventMessage)
	application.RegisterEvent[Activity](EventActivity)
	application.RegisterEvent[parley.State](EventState)
}

// Emit pushes an event to the frontend. It is a function, not the
// application's event manager, because services exist before the app does.
type Emit func(name string, data any)

// SaveDialog asks where to save a file; "" means cancelled.
type SaveDialog func(title, filename string) (string, error)

// ParleyService provisions the two agents when the app starts, runs one
// conversation at a time between them, and deletes their sandboxes when
// the app quits.
type ParleyService struct {
	emit Emit
	save SaveDialog
	ctx  context.Context

	mu     sync.Mutex
	client *sandbox.Client
	agents [2]*parley.Agent
	states [2]AgentState
	conv   *parley.Conversation
}

func New(emit Emit, save SaveDialog) *ParleyService {
	s := &ParleyService{emit: emit, save: save}
	for seat, p := range []parley.Profile{parley.Claude, parley.Codex} {
		s.states[seat] = AgentState{Seat: seat, Name: p.Name, Kit: p.Kit, Status: "provisioning"}
	}
	return s
}

func (s *ParleyService) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	s.ctx = ctx
	client, err := sbx.NewClient()
	if err != nil {
		for seat := range s.states {
			s.setAgent(seat, func(a *AgentState) { a.Status, a.Error = "failed", err.Error() })
		}
		return nil
	}
	s.client = client
	go s.provisionAll()
	go s.keepAlive()
	return nil
}

// ServiceShutdown stops the conversation and deletes both sandboxes.
func (s *ParleyService) ServiceShutdown() error {
	s.Stop()
	s.mu.Lock()
	agents := s.agents
	s.mu.Unlock()
	var wg sync.WaitGroup
	for _, a := range agents {
		if a != nil {
			wg.Go(func() { _ = sbx.Delete(context.Background(), a.Box) })
		}
	}
	wg.Wait()
	return nil
}

func (s *ParleyService) provisionAll() {
	var wg sync.WaitGroup
	for seat, p := range []parley.Profile{parley.Claude, parley.Codex} {
		wg.Go(func() { s.provision(seat, p) })
	}
	wg.Wait()
}

func (s *ParleyService) provision(seat int, p parley.Profile) {
	s.setAgent(seat, func(a *AgentState) { a.Status, a.Error = "provisioning", "" })
	agent, err := parley.Provision(s.ctx, s.client, p, sandboxTimeout)
	if err != nil {
		s.setAgent(seat, func(a *AgentState) { a.Status, a.Error = "failed", cli.Describe(err) })
		return
	}
	s.mu.Lock()
	s.agents[seat] = agent
	s.mu.Unlock()
	s.setAgent(seat, func(a *AgentState) {
		a.Status, a.SandboxID, a.Credential = "ready", agent.Box.ID(), agent.Credential()
	})
}

// keepAlive pushes the sandboxes' deadline back while the app runs.
func (s *ParleyService) keepAlive() {
	t := time.NewTicker(sandboxTimeout / 4)
	defer t.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-t.C:
		}
		s.mu.Lock()
		agents := s.agents
		s.mu.Unlock()
		for _, a := range agents {
			if a != nil {
				_ = a.Box.RenewTimeout(s.ctx, sandboxTimeout)
			}
		}
	}
}

func (s *ParleyService) setAgent(seat int, fn func(*AgentState)) {
	s.mu.Lock()
	fn(&s.states[seat])
	states := s.states
	s.mu.Unlock()
	s.emit(EventAgents, states[:])
}

// Agents returns both agents' state.
func (s *ParleyService) Agents() []AgentState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]AgentState(nil), s.states[:]...)
}

// Retry provisions again the agents whose sandbox could not be created.
func (s *ParleyService) Retry() {
	if s.client == nil {
		return
	}
	for seat, p := range []parley.Profile{parley.Claude, parley.Codex} {
		s.mu.Lock()
		failed := s.states[seat].Status == "failed"
		s.mu.Unlock()
		if failed {
			go s.provision(seat, p)
		}
	}
}

func (s *ParleyService) Scenarios() []parley.Scenario { return parley.Scenarios }

// Start begins a new conversation; the previous one is stopped.
func (s *ParleyService) Start(cfg parley.Config) error {
	s.mu.Lock()
	a, b, old := s.agents[0], s.agents[1], s.conv
	s.mu.Unlock()
	if a == nil || b == nil {
		return errors.New("both agents must be ready first")
	}
	if old != nil {
		old.Stop()
	}
	k := &sink{s: s}
	conv, err := parley.NewConversation(cfg, [2]parley.Speaker{a, b}, parley.MirrorAgents([2]*parley.Agent{a, b}), k)
	if err != nil {
		return err
	}
	k.conv = conv
	s.mu.Lock()
	s.conv = conv
	s.mu.Unlock()
	go conv.Run(s.ctx)
	return nil
}

// Interject adds the moderator's message. After the conversation ended, it
// goes on for two more turns so the agents can answer.
func (s *ParleyService) Interject(text string) error {
	conv := s.current()
	if conv == nil {
		return errors.New("start a conversation first")
	}
	if err := conv.Interject(text); err != nil {
		return err
	}
	if p := conv.State().Phase; p == parley.PhaseFinished || p == parley.PhaseStopped {
		conv.Extend(2)
		go conv.Run(s.ctx)
	}
	return nil
}

// More allows more turns and goes on, after the conversation ended.
func (s *ParleyService) More(turns int) {
	if conv := s.current(); conv != nil {
		conv.Extend(max(turns, 1))
		go conv.Run(s.ctx)
	}
}

func (s *ParleyService) Pause() {
	if conv := s.current(); conv != nil {
		conv.Pause()
	}
}

func (s *ParleyService) Resume() {
	if conv := s.current(); conv != nil {
		conv.Resume()
	}
}

func (s *ParleyService) Stop() {
	if conv := s.current(); conv != nil {
		conv.Stop()
	}
}

// Export saves the transcript as Markdown; it returns the path, "" when the
// user cancelled.
func (s *ParleyService) Export() (string, error) {
	conv := s.current()
	if conv == nil {
		return "", errors.New("nothing to export yet")
	}
	path, err := s.save("Export the conversation", "parley-"+time.Now().Format("2006-01-02-1504")+".md")
	if err != nil || path == "" {
		return "", err
	}
	return path, os.WriteFile(path, []byte(conv.Markdown()), 0o644)
}

// Files lists a directory of an agent's workspace.
func (s *ParleyService) Files(ctx context.Context, seat int, dir string) ([]remote.Entry, error) {
	a, err := s.agent(seat)
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(dir, "/") {
		dir = parley.Workspace
	}
	entries, err := remote.ListDir(ctx, a.Box, dir)
	if entries == nil {
		entries = []remote.Entry{}
	}
	return entries, describe(err)
}

// ReadFile reads a text file of an agent's sandbox.
func (s *ParleyService) ReadFile(ctx context.Context, seat int, path string) (string, error) {
	a, err := s.agent(seat)
	if err != nil {
		return "", err
	}
	data, err := remote.ReadFile(ctx, a.Box, path)
	return string(data), describe(err)
}

func (s *ParleyService) agent(seat int) (*parley.Agent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if seat < 0 || seat > 1 || s.agents[seat] == nil {
		return nil, errors.New("that agent is not ready")
	}
	return s.agents[seat], nil
}

func (s *ParleyService) current() *parley.Conversation {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.conv
}

func describe(err error) error {
	if err == nil {
		return nil
	}
	return errors.New(cli.Describe(err))
}

// sink forwards a conversation's events to the frontend while it is the
// current one: a stopped conversation reports its end after a new one may
// have started, and that must not reach the screen.
type sink struct {
	s    *ParleyService
	conv *parley.Conversation
}

func (k *sink) forward(name string, data any) {
	if k.s.current() == k.conv {
		k.s.emit(name, data)
	}
}

func (k *sink) Message(m parley.Message) { k.forward(EventMessage, m) }
func (k *sink) Activity(seat int, line string) {
	k.forward(EventActivity, Activity{Seat: seat, Line: line})
}
func (k *sink) State(st parley.State) { k.forward(EventState, st) }
