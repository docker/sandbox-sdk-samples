//go:build unix

package termconsole

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	sandbox "github.com/docker/sandbox-sdk/go"
)

func (c *Console) Resizes(ctx context.Context) <-chan sandbox.ProcessTerminalSize {
	ch := make(chan sandbox.ProcessTerminalSize, 1)
	winch := make(chan os.Signal, 1)
	signal.Notify(winch, syscall.SIGWINCH)
	go func() {
		defer close(ch)
		defer signal.Stop(winch)
		for {
			select {
			case <-ctx.Done():
				return
			case <-winch:
				select {
				case ch <- c.Size():
				default: // a newer size will follow
				}
			}
		}
	}()
	return ch
}

func enableVirtualTerminalOutput(*os.File) (restore func() error) {
	return func() error { return nil }
}
