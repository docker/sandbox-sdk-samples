//go:build windows

package termconsole

import (
	"context"
	"os"
	"time"

	sandbox "github.com/docker/sandbox-sdk/go"
	"golang.org/x/sys/windows"
)

const sizePollInterval = 250 * time.Millisecond

// Windows has no SIGWINCH, so a resize is noticed by polling the size.
func (c *Console) Resizes(ctx context.Context) <-chan sandbox.ProcessTerminalSize {
	return pollSizes(ctx, c.Size, sizePollInterval)
}

// term.MakeRaw only turns on virtual terminal input, and Bubble Tea puts the
// original output mode back when it releases the terminal.
func enableVirtualTerminalOutput(out *os.File) (restore func() error) {
	handle := windows.Handle(out.Fd())
	var mode uint32
	if windows.GetConsoleMode(handle, &mode) != nil {
		return func() error { return nil }
	}
	if windows.SetConsoleMode(handle, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING) != nil {
		return func() error { return nil }
	}
	return func() error { return windows.SetConsoleMode(handle, mode) }
}
