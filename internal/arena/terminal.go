package arena

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	sandbox "github.com/docker/sandbox-sdk/go"
)

// TerminalSink receives what interactive terminals print, from the terminal's own goroutine.
type TerminalSink interface {
	TerminalOutput(terminalID string, data []byte)
	TerminalExited(terminalID string, exitCode int, err string)
}

// Terminals are interactive shells into sandboxes, on a pseudo-terminal, for a person to jump in.
type Terminals struct {
	client *sandbox.Client
	sink   TerminalSink

	mu       sync.Mutex
	sessions map[string]*terminal
}

type terminal struct {
	process *sandbox.Process
	attach  *sandbox.Attachment
	cancel  context.CancelFunc
}

// NewTerminals opens shells with the client and reports their output to sink.
func NewTerminals(client *sandbox.Client, sink TerminalSink) *Terminals {
	return &Terminals{client: client, sink: sink, sessions: map[string]*terminal{}}
}

// Open starts a login shell in dir on a pseudo-terminal of the given size and attaches to it.
func (t *Terminals) Open(ctx context.Context, sandboxID, dir string, cols, rows int) (string, error) {
	box, err := t.client.Sandboxes.Get(ctx, sandboxID)
	if err != nil {
		return "", err
	}
	if box.Status() != sandbox.SandboxStatusRunning {
		return "", fmt.Errorf("the sandbox is %s", box.Status())
	}
	cmd := box.Command("bash", "-l")
	cmd.Dir = dir
	size := sandbox.ProcessTerminalSize{Cols: max(cols, 20), Rows: max(rows, 5)}
	process, err := cmd.Start(ctx, sandbox.WithProcessPTY(size), sandbox.WithProcessTag("arena-terminal"), sandbox.WithProcessLabel("Jump-in shell"))
	if err != nil {
		return "", err
	}

	// The session outlives the call that opened it.
	sessionCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	attach, err := process.Attach(sessionCtx)
	if err != nil {
		cancel()
		_ = process.Signal(context.WithoutCancel(ctx), sandbox.SignalKill)
		return "", err
	}
	id := newTerminalID()
	t.mu.Lock()
	t.sessions[id] = &terminal{process: process, attach: attach, cancel: cancel}
	t.mu.Unlock()

	go t.pump(id, attach)
	return id, nil
}

// pump copies the terminal's output to the sink until the shell exits or the terminal closes.
func (t *Terminals) pump(id string, attach *sandbox.Attachment) {
	buf := make([]byte, 32*1024)
	out := attach.Output()
	var readErr error
	for {
		n, err := out.Read(buf)
		if n > 0 {
			t.sink.TerminalOutput(id, append([]byte(nil), buf[:n]...))
		}
		if err != nil {
			if !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrClosedPipe) {
				readErr = err
			}
			break
		}
	}
	exit, err := attach.Wait()
	msg := ""
	switch {
	case readErr != nil:
		msg = describeError(readErr)
	case err != nil && !errors.Is(err, io.ErrClosedPipe):
		msg = describeError(err)
	}
	t.forget(id)
	t.sink.TerminalExited(id, exit.ExitCode, msg)
}

// Write types into the terminal.
func (t *Terminals) Write(id string, data []byte) error {
	s, err := t.session(id)
	if err != nil {
		return err
	}
	_, err = s.attach.Stdin().Write(data)
	return err
}

// Resize changes the terminal's size.
func (t *Terminals) Resize(id string, cols, rows int) error {
	s, err := t.session(id)
	if err != nil {
		return err
	}
	return s.attach.Resize(sandbox.ProcessTerminalSize{Cols: max(cols, 20), Rows: max(rows, 5)})
}

// Close hangs the shell up and detaches.
func (t *Terminals) Close(id string) {
	s, err := t.session(id)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = s.process.Signal(ctx, sandbox.SignalHup)
	_ = s.attach.Close()
	s.cancel()
}

// CloseAll closes every terminal.
func (t *Terminals) CloseAll() {
	t.mu.Lock()
	ids := make([]string, 0, len(t.sessions))
	for id := range t.sessions {
		ids = append(ids, id)
	}
	t.mu.Unlock()
	for _, id := range ids {
		t.Close(id)
	}
}

func (t *Terminals) session(id string) (*terminal, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	s, ok := t.sessions[id]
	if !ok {
		return nil, fmt.Errorf("terminal %s is closed", id)
	}
	return s, nil
}

func (t *Terminals) forget(id string) {
	t.mu.Lock()
	s, ok := t.sessions[id]
	delete(t.sessions, id)
	t.mu.Unlock()
	if ok {
		s.cancel()
	}
}

func newTerminalID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return "t" + hex.EncodeToString(b)
}
