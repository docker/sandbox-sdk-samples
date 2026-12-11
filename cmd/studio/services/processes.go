package services

import (
	"context"
	"encoding/base64"
	"sync"
	"time"

	sandbox "github.com/docker/sandbox-sdk/go"
)

type ProcessView struct {
	ID        string    `json:"id"`
	PID       int       `json:"pid"`
	Status    string    `json:"status"`
	ExitCode  *int      `json:"exit_code"`
	Tag       string    `json:"tag"`
	Label     string    `json:"label"`
	CreatedAt time.Time `json:"created_at"`
}

type OutputChunk struct {
	Data     string `json:"data"` // base64 of every stream, in order
	Position uint64 `json:"position"`
	Exited   bool   `json:"exited"`
	ExitCode int    `json:"exit_code"`
}

// ProcessService lists processes, reads their output and signals them.
type ProcessService struct {
	hub *Hub

	mu    sync.Mutex
	procs map[string]*sandbox.Process
}

func NewProcessService(hub *Hub) *ProcessService {
	s := &ProcessService{hub: hub, procs: map[string]*sandbox.Process{}}
	hub.OnSwitch(func() {
		s.mu.Lock()
		s.procs = map[string]*sandbox.Process{}
		s.mu.Unlock()
	})
	return s
}

func (s *ProcessService) List(ctx context.Context, sandboxID string) ([]ProcessView, error) {
	box, err := s.hub.Sandbox(ctx, sandboxID)
	if err != nil {
		return nil, err
	}
	views := []ProcessView{}
	for p, err := range box.ListProcesses(ctx, sandbox.ProcessListOptions{OrderBy: sandbox.ProcessOrderCreatedAtDesc}) {
		if err != nil {
			return nil, uiError(err)
		}
		s.remember(p)
		views = append(views, viewOf(p.Info()))
	}
	return views, nil
}

// Start runs command in the background and returns it at once.
func (s *ProcessService) Start(ctx context.Context, sandboxID, command string) (ProcessView, error) {
	box, err := s.hub.Sandbox(ctx, sandboxID)
	if err != nil {
		return ProcessView{}, err
	}
	p, err := box.Command("bash", "-lc", command).Start(ctx, sandbox.WithTag("job"), sandbox.WithLabel(command))
	if err != nil {
		return ProcessView{}, uiError(err)
	}
	s.remember(p)
	return viewOf(p.Info()), nil
}

// Output returns what the process wrote after position from: call it again
// with the returned position for what is new.
func (s *ProcessService) Output(ctx context.Context, sandboxID, processID string, from uint64) (OutputChunk, error) {
	p, err := s.process(ctx, sandboxID, processID)
	if err != nil {
		return OutputChunk{}, err
	}
	out, err := p.ReadOutput(ctx, from)
	if err != nil {
		return OutputChunk{}, uiError(err)
	}
	chunk := OutputChunk{Data: base64.StdEncoding.EncodeToString(out.Combined()), Position: out.Position}
	if out.Exited != nil {
		chunk.Exited, chunk.ExitCode = true, out.Exited.ExitCode
	}
	return chunk, nil
}

func (s *ProcessService) Signal(ctx context.Context, sandboxID, processID, signal string) error {
	p, err := s.process(ctx, sandboxID, processID)
	if err != nil {
		return err
	}
	return uiError(p.Signal(ctx, sandbox.Signal(signal)))
}

func (s *ProcessService) process(ctx context.Context, sandboxID, processID string) (*sandbox.Process, error) {
	s.mu.Lock()
	p, ok := s.procs[processID]
	s.mu.Unlock()
	if ok {
		return p, nil
	}
	box, err := s.hub.Sandbox(ctx, sandboxID)
	if err != nil {
		return nil, err
	}
	p, err = box.GetProcess(ctx, processID)
	if err != nil {
		return nil, uiError(err)
	}
	s.remember(p)
	return p, nil
}

func (s *ProcessService) remember(p *sandbox.Process) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.procs[p.ID()] = p
}

func viewOf(info sandbox.ProcessInfo) ProcessView {
	return ProcessView{
		ID: info.ID, PID: info.PID, Status: string(info.Status), ExitCode: info.ExitCode,
		Tag: info.Tag, Label: info.Label, CreatedAt: info.CreatedAt,
	}
}

func sandboxExit(code int) sandbox.ProcessExit { return sandbox.ProcessExit{ExitCode: code} }
