// Package cli holds the boilerplate every example program shares: a context
// cancelled on Ctrl-C / SIGTERM, error reporting, and exit codes.
package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	sandbox "github.com/docker/sandbox-sdk/go"
)

// ExitCode is an error that carries the process exit code to use.
// A nil Err exits silently with Code.
type ExitCode struct {
	Code int
	Err  error
}

func (e ExitCode) Error() string {
	if e.Err == nil {
		return fmt.Sprintf("exit code %d", e.Code)
	}
	return e.Err.Error()
}

func (e ExitCode) Unwrap() error { return e.Err }

// Main runs fn with a context cancelled on Ctrl-C, SIGTERM and SIGPIPE, and
// exits the process with the right code. Catching SIGPIPE matters: by
// default `prog | head` kills a Go program at its next write, before any
// deferred cleanup (deleting a sandbox) can run.
func Main(fn func(ctx context.Context) error) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGPIPE)
	err := fn(ctx)
	stop()
	os.Exit(report(err))
}

func report(err error) int {
	if err == nil {
		return 0
	}
	var ec ExitCode
	if errors.As(err, &ec) {
		if ec.Err != nil {
			fmt.Fprintln(os.Stderr, "error:", ec.Err)
		}
		return ec.Code
	}
	if errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, "interrupted")
		return 130
	}
	fmt.Fprintln(os.Stderr, "error:", Describe(err))
	return 1
}

// Describe formats err, adding what an API error says about its cause: the
// field to correct, or the reason.
func Describe(err error) string {
	msg := err.Error()
	var apiErr *sandbox.Error
	if errors.As(err, &apiErr) {
		if f := apiErr.Details.Field; f != "" {
			msg += " [field " + f + "]"
		}
		if r := apiErr.Details.Reason; r != "" {
			msg += " [reason " + r + "]"
		}
		if apiErr.Info != "" {
			msg += " " + apiErr.Info
		}
	}
	return msg
}
