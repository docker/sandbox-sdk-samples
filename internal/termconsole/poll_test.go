package termconsole

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	sandbox "github.com/docker/sandbox-sdk/go"
)

const testInterval = 250 * time.Millisecond

func startPolling(t *testing.T, initial sandbox.ProcessTerminalSize) (sizes <-chan sandbox.ProcessTerminalSize, resize func(sandbox.ProcessTerminalSize), stop context.CancelFunc) {
	var current atomic.Pointer[sandbox.ProcessTerminalSize]
	resize = func(s sandbox.ProcessTerminalSize) { current.Store(&s) }
	resize(initial)
	ctx, stop := context.WithCancel(t.Context())
	sizes = pollSizes(ctx, func() sandbox.ProcessTerminalSize { return *current.Load() }, testInterval)
	synctest.Wait()
	return sizes, resize, stop
}

func TestPollSizesSendsASizeThatChanged(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sizes, resize, stop := startPolling(t, sandbox.ProcessTerminalSize{Rows: 24, Cols: 80})
		defer stop()
		want := sandbox.ProcessTerminalSize{Rows: 40, Cols: 120}
		resize(want)
		time.Sleep(testInterval)
		synctest.Wait()
		if got := <-sizes; got != want {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})
}

func TestPollSizesSendsNothingWhileTheSizeIsUnchanged(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sizes, _, stop := startPolling(t, sandbox.ProcessTerminalSize{Rows: 24, Cols: 80})
		defer stop()
		time.Sleep(5 * testInterval)
		synctest.Wait()
		select {
		case got := <-sizes:
			t.Fatalf("unexpected size %+v", got)
		default:
		}
	})
}

func TestPollSizesRetriesASizeDroppedOnAFullChannel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sizes, resize, stop := startPolling(t, sandbox.ProcessTerminalSize{Rows: 24, Cols: 80})
		defer stop()
		first := sandbox.ProcessTerminalSize{Rows: 30, Cols: 100}
		second := sandbox.ProcessTerminalSize{Rows: 40, Cols: 120}
		resize(first)
		time.Sleep(testInterval)
		synctest.Wait()
		resize(second)
		time.Sleep(testInterval)
		synctest.Wait()
		if got := <-sizes; got != first {
			t.Fatalf("got %+v, want %+v", got, first)
		}
		time.Sleep(testInterval)
		synctest.Wait()
		if got := <-sizes; got != second {
			t.Fatalf("got %+v, want %+v", got, second)
		}
	})
}

func TestPollSizesClosesWhenTheContextEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sizes, _, stop := startPolling(t, sandbox.ProcessTerminalSize{Rows: 24, Cols: 80})
		stop()
		synctest.Wait()
		if _, ok := <-sizes; ok {
			t.Fatal("channel still open after the context ended")
		}
	})
}
