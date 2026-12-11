package services

import (
	"context"
	"encoding/base64"

	"github.com/docker/sandbox-sdk-samples/internal/arena"
	sandbox "github.com/docker/sandbox-sdk/go"
)

// TerminalService gives the frontend interactive shells into sandboxes.
type TerminalService struct {
	terminals *arena.Terminals
}

// NewTerminalService opens shells with client.
func NewTerminalService(client *sandbox.Client) *TerminalService {
	return &TerminalService{terminals: arena.NewTerminals(client, terminalEvents{})}
}

// Open starts a shell in dir and returns its id; output arrives as terminal:data events.
func (s *TerminalService) Open(ctx context.Context, sandboxID, dir string, cols, rows int) (string, error) {
	return s.terminals.Open(ctx, sandboxID, dir, cols, rows)
}

// Write types data, as the terminal emulator produced it, into the shell.
func (s *TerminalService) Write(id, data string) error { return s.terminals.Write(id, []byte(data)) }

// Resize changes the shell's terminal size.
func (s *TerminalService) Resize(id string, cols, rows int) error {
	return s.terminals.Resize(id, cols, rows)
}

// Close ends the shell.
func (s *TerminalService) Close(id string) { s.terminals.Close(id) }

// ServiceShutdown closes every shell.
func (s *TerminalService) ServiceShutdown() error {
	s.terminals.CloseAll()
	return nil
}

type terminalEvents struct{}

func (terminalEvents) TerminalOutput(id string, data []byte) {
	emit(EventTerminalData, TerminalData{ID: id, Data: base64.StdEncoding.EncodeToString(data)})
}

func (terminalEvents) TerminalExited(id string, exitCode int, err string) {
	emit(EventTerminalExit, TerminalExit{ID: id, ExitCode: exitCode, Error: err})
}
