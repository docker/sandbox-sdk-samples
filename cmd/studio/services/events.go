package services

import (
	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/docker/sandbox-sdk-samples/internal/agent"
)

// Events pushed to the frontend. Registering them gives the frontend typed
// listeners in the generated bindings.
const (
	EventSandboxes      = "sandboxes:changed"
	EventTerminalOutput = "terminal:output"
	EventTerminalExit   = "terminal:exit"
	EventAgent          = "agent:event"
	EventAgentDone      = "agent:done"
	EventNavigate       = "app:navigate"
	EventBackend        = "backend:changed"
)

type TerminalOutput struct {
	ID   string `json:"id"`
	Data string `json:"data"` // base64: terminal output is bytes, not always UTF-8
}

type TerminalExit struct {
	ID       string `json:"id"`
	ExitCode int    `json:"exit_code"`
	Error    string `json:"error,omitempty"`
}

type AgentUpdate struct {
	SandboxID string      `json:"sandbox_id"`
	Event     agent.Event `json:"event"`
}

type AgentDone struct {
	SandboxID string `json:"sandbox_id"`
	Error     string `json:"error,omitempty"`
}

type Navigate struct {
	SandboxID string `json:"sandbox_id"`
}

func init() {
	application.RegisterEvent[[]SandboxSummary](EventSandboxes)
	application.RegisterEvent[TerminalOutput](EventTerminalOutput)
	application.RegisterEvent[TerminalExit](EventTerminalExit)
	application.RegisterEvent[AgentUpdate](EventAgent)
	application.RegisterEvent[AgentDone](EventAgentDone)
	application.RegisterEvent[Navigate](EventNavigate)
	application.RegisterEvent[BackendStatus](EventBackend)
}
