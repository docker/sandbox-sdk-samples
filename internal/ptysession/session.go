// Package ptysession runs an interactive program on a pseudo-terminal in a
// sandbox and exposes it as plain operations: write keystrokes, resize,
// read output, wait, close. It knows nothing about how the terminal is
// displayed; webterm carries it over a WebSocket, studio over app events.
package ptysession

import (
	"context"
	"io"
	"iter"
	"time"

	sandbox "github.com/docker/sandbox-sdk/go"
)

// Session is one program on one pseudo-terminal.
type Session struct {
	proc  *sandbox.Process
	att   *sandbox.Attachment
	stdin io.WriteCloser
}

// Start starts cmd (with its Env, Dir and User) on a pseudo-terminal
// of the given size and attaches to it. ctx bounds the whole session, not
// only the start.
func Start(ctx context.Context, cmd *sandbox.Cmd, size sandbox.ProcessTerminalSize, opts ...sandbox.ProcessOption) (*Session, error) {
	proc, err := cmd.Start(ctx, append([]sandbox.ProcessOption{sandbox.WithProcessPTY(size)}, opts...)...)
	if err != nil {
		return nil, err
	}
	att, err := proc.Attach(ctx)
	if err != nil {
		hangup(ctx, proc)
		return nil, err
	}
	return &Session{proc: proc, att: att, stdin: att.Stdin()}, nil
}

func (s *Session) ProcessID() string { return s.proc.ID() }

// Write sends keystrokes.
func (s *Session) Write(p []byte) (int, error) { return s.stdin.Write(p) }

func (s *Session) Resize(size sandbox.ProcessTerminalSize) error { return s.att.Resize(size) }

func (s *Session) Signal(ctx context.Context, sig sandbox.Signal) error {
	return s.proc.Signal(ctx, sig)
}

// Output yields the terminal's output as it arrives, until the program
// exits; then call Wait for its exit.
func (s *Session) Output() iter.Seq2[[]byte, error] {
	return func(yield func([]byte, error) bool) {
		for chunk, err := range s.att.OutputChunked() {
			if !yield(chunk.Data, err) || err != nil {
				return
			}
		}
	}
}

func (s *Session) Wait() (sandbox.ProcessExit, error) { return s.att.Wait() }

// Close hangs up the program, as closing a terminal window does, and ends
// the attachment. It works after ctx ended.
func (s *Session) Close(ctx context.Context) error {
	hangup(ctx, s.proc)
	return s.att.Close()
}

func hangup(ctx context.Context, proc *sandbox.Process) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	_ = proc.Signal(ctx, sandbox.SignalHup)
}
