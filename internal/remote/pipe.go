// Package remote moves bytes in and out of a sandbox on top of its process
// API: a command with stdin, files, and whole directories as tar streams.
// It needs `sh` in the sandbox image.
package remote

import (
	"context"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	sandbox "github.com/docker/sandbox-sdk/go"
	"golang.org/x/sync/errgroup"
)

// Command is a process for Pipe to run.
type Command struct {
	Argv []string
	Env  map[string]string
	Dir  string
	User string
}

// Environ lists env as the sorted KEY=value entries Cmd.Env takes.
func Environ(env map[string]string) []string {
	var entries []string
	for _, k := range slices.Sorted(maps.Keys(env)) {
		entries = append(entries, k+"="+env[k])
	}
	return entries
}

// gate holds the process back until Pipe is attached and sends a newline.
// A process that writes fast before anyone reads it overruns the output the
// API retains, and an attach after that is refused; held back, it is read
// live from its first byte.
const gate = `IFS= read -r _ && exec "$@"`

// Piped is a running command whose stdio is connected by StartPipe.
type Piped struct {
	proc *sandbox.Process
	att  *sandbox.Attachment
	io   errgroup.Group
	ctx  context.Context
}

// StartPipe starts c in box with stdin fed from in and stdout and stderr
// copied to the given writers (nil discards). Call Wait for the exit.
func StartPipe(ctx context.Context, box *sandbox.Sandbox, c Command, in io.Reader, stdout, stderr io.Writer) (*Piped, error) {
	if len(c.Argv) == 0 {
		return nil, fmt.Errorf("remote: empty command")
	}
	cmd := box.Command("sh", append([]string{"-c", gate, "sh"}, c.Argv...)...)
	cmd.Env, cmd.Dir, cmd.User = Environ(c.Env), c.Dir, c.User

	proc, err := cmd.Start(ctx)
	if err != nil {
		return nil, err
	}
	att, err := proc.Attach(ctx)
	if err != nil {
		kill(ctx, proc)
		return nil, err
	}
	p := &Piped{proc: proc, att: att, ctx: ctx}
	outR, errR := att.Streams()
	p.io.Go(func() error { return copyTo(stdout, outR) })
	p.io.Go(func() error { return copyTo(stderr, errR) })
	go feed(att.Stdin(), in)
	return p, nil
}

// Signal sends a signal to the command.
func (p *Piped) Signal(ctx context.Context, sig sandbox.Signal) error {
	return p.proc.Signal(ctx, sig)
}

// Wait waits for the output to be copied and the command to exit. A
// non-zero exit is a result, not an error; on an error the command is
// killed.
func (p *Piped) Wait() (sandbox.ProcessExit, error) {
	defer func() { _ = p.att.Close() }()
	if err := p.io.Wait(); err != nil {
		kill(p.ctx, p.proc)
		return sandbox.ProcessExit{}, err
	}
	exit, err := p.att.Wait()
	if err != nil {
		kill(p.ctx, p.proc)
	}
	return exit, err
}

// Pipe is StartPipe then Wait.
func Pipe(ctx context.Context, box *sandbox.Sandbox, c Command, in io.Reader, stdout, stderr io.Writer) (sandbox.ProcessExit, error) {
	p, err := StartPipe(ctx, box, c, in, stdout, stderr)
	if err != nil {
		return sandbox.ProcessExit{}, err
	}
	return p.Wait()
}

// feed opens the gate, copies in to the process's stdin and closes it.
// Errors are ignored on purpose: a process that exits without reading all
// of its stdin closes the pipe, and the outcome is reported by the exit.
func feed(stdin io.WriteCloser, in io.Reader) {
	if _, err := io.WriteString(stdin, "\n"); err == nil && in != nil {
		_, _ = io.Copy(stdin, in)
	}
	_ = stdin.Close()
}

func copyTo(w io.Writer, r io.Reader) error {
	if w == nil {
		w = io.Discard
	}
	_, err := io.Copy(w, r)
	return err
}

func kill(ctx context.Context, proc *sandbox.Process) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	_ = proc.Signal(ctx, sandbox.SignalKill)
}

// ExitErr turns a non-zero exit into an error carrying stderr, for callers
// for whom a failed command is a failure.
func ExitErr(what string, exit sandbox.ProcessExit, stderr []byte) error {
	if exit.ExitCode == 0 {
		return nil
	}
	if s := strings.TrimSpace(string(stderr)); s != "" {
		return fmt.Errorf("%s: exit code %d: %s", what, exit.ExitCode, s)
	}
	return fmt.Errorf("%s: exit code %d", what, exit.ExitCode)
}
