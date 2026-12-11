package remote

import (
	"bytes"
	"context"
	"errors"
	"io"
	"time"

	sandbox "github.com/docker/sandbox-sdk/go"
)

// Limits bound a command whose author is not trusted to stop on its own:
// a snippet from a user, a command from a model.
type Limits struct {
	Timeout   time.Duration // wall clock; 0: none
	MaxOutput int           // bytes kept per stream; past it the command is killed; 0: no cap
}

// Result is the outcome of RunLimited.
type Result struct {
	Stdout    []byte
	Stderr    []byte
	ExitCode  int // -1 when the command was stopped by a limit
	TimedOut  bool
	Truncated bool
	Duration  time.Duration
}

var (
	errTimedOut    = errors.New("timed out")
	errOutputLimit = errors.New("output limit reached")
)

// RunLimited runs c like Pipe, stopping it when it runs past the timeout or
// writes more than the output cap. Hitting a limit is a Result, not an
// error; errors are failures to run the command at all.
func RunLimited(ctx context.Context, box *sandbox.Sandbox, c Command, stdin io.Reader, lim Limits) (Result, error) {
	runCtx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	if lim.Timeout > 0 {
		var cancel context.CancelFunc
		runCtx, cancel = context.WithTimeoutCause(runCtx, lim.Timeout, errTimedOut)
		defer cancel()
	}
	full := func() { stop(errOutputLimit) }
	stdout := &capped{max: lim.MaxOutput, full: full}
	stderr := &capped{max: lim.MaxOutput, full: full}

	start := time.Now()
	exit, err := Pipe(runCtx, box, c, stdin, stdout, stderr)
	res := Result{
		Stdout:    stdout.buf.Bytes(),
		Stderr:    stderr.buf.Bytes(),
		ExitCode:  exit.ExitCode,
		Truncated: stdout.truncated || stderr.truncated,
		Duration:  time.Since(start),
	}
	if err != nil && ctx.Err() == nil {
		switch context.Cause(runCtx) {
		case errTimedOut:
			res.TimedOut, res.ExitCode = true, -1
			return res, nil
		case errOutputLimit:
			res.ExitCode = -1
			return res, nil
		}
	}
	return res, err
}

// capped keeps the first max bytes written and calls full once when more
// arrive, so a command that floods its output is stopped, not buffered.
// The buffer is a named field, not embedded: an embedded bytes.Buffer would
// promote ReadFrom, and io.Copy would fill it without going through Write.
type capped struct {
	buf       bytes.Buffer
	max       int
	full      func()
	truncated bool
}

func (c *capped) String() string { return c.buf.String() }

func (c *capped) Write(p []byte) (int, error) {
	if c.max <= 0 {
		return c.buf.Write(p)
	}
	if room := c.max - c.buf.Len(); room < len(p) {
		c.buf.Write(p[:max(room, 0)])
		if !c.truncated {
			c.truncated = true
			c.full()
		}
		return len(p), nil
	}
	return c.buf.Write(p)
}
