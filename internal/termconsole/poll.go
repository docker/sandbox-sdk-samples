package termconsole

import (
	"context"
	"time"

	sandbox "github.com/docker/sandbox-sdk/go"
)

// pollSizes sends the size whenever it differs from the last one delivered.
// A size the reader has not taken yet is retried on the next tick.
func pollSizes(ctx context.Context, size func() sandbox.ProcessTerminalSize, interval time.Duration) <-chan sandbox.ProcessTerminalSize {
	ch := make(chan sandbox.ProcessTerminalSize, 1)
	go func() {
		defer close(ch)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		last := size()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				current := size()
				if current == last {
					continue
				}
				select {
				case ch <- current:
					last = current
				default:
				}
			}
		}
	}()
	return ch
}
