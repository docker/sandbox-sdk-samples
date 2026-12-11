package services

import (
	"context"
	"errors"
	"os"
	"sync"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/docker/sandbox-sdk-samples/internal/agent"
	"github.com/docker/sandbox-sdk-samples/internal/toolbox"
)

// AgentService holds one Claude conversation per sandbox. Ask returns at
// once; progress arrives as EventAgent and the end as EventAgentDone.
type AgentService struct {
	hub *Hub
	ctx context.Context

	mu       sync.Mutex
	sessions map[string]*agentSession
}

type agentSession struct {
	agent  *agent.Agent
	cancel context.CancelFunc // non-nil while a prompt runs
}

func NewAgentService(hub *Hub) *AgentService {
	s := &AgentService{hub: hub, sessions: map[string]*agentSession{}}
	hub.OnSwitch(func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		for id, sess := range s.sessions {
			if sess.cancel != nil {
				sess.cancel()
			}
			delete(s.sessions, id)
		}
	})
	return s
}

func (s *AgentService) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	s.ctx = ctx
	return nil
}

// Available reports whether an Anthropic API key is configured.
func (s *AgentService) Available() bool { return os.Getenv("ANTHROPIC_API_KEY") != "" }

func (s *AgentService) Ask(ctx context.Context, sandboxID, prompt string) error {
	if !s.Available() {
		return errors.New("set ANTHROPIC_API_KEY before starting Sandbox Studio to use the agent")
	}
	box, err := s.hub.Sandbox(ctx, sandboxID)
	if err != nil {
		return err
	}

	s.mu.Lock()
	sess, ok := s.sessions[sandboxID]
	if !ok {
		sess = &agentSession{agent: agent.New(anthropic.NewClient(), toolbox.New(), box, agent.Options{})}
		s.sessions[sandboxID] = sess
	}
	if sess.cancel != nil {
		s.mu.Unlock()
		return errors.New("the agent is still working on the previous prompt")
	}
	// The prompt outlives this call: it is bounded by the app and Cancel.
	runCtx, cancel := context.WithCancel(s.ctx)
	sess.cancel = cancel
	s.mu.Unlock()

	go func() {
		err := sess.agent.Ask(runCtx, prompt, func(e agent.Event) {
			s.hub.Emit(EventAgent, AgentUpdate{SandboxID: sandboxID, Event: e})
		})
		s.mu.Lock()
		sess.cancel = nil
		s.mu.Unlock()
		cancel()
		done := AgentDone{SandboxID: sandboxID}
		if err != nil {
			done.Error = uiError(err).Error()
		}
		s.hub.Emit(EventAgentDone, done)
	}()
	return nil
}

// Cancel stops the prompt the agent is working on in a sandbox.
func (s *AgentService) Cancel(sandboxID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sess, ok := s.sessions[sandboxID]; ok && sess.cancel != nil {
		sess.cancel()
	}
}

// Reset forgets the conversation of a sandbox.
func (s *AgentService) Reset(sandboxID string) {
	s.Cancel(sandboxID)
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, sandboxID)
}
