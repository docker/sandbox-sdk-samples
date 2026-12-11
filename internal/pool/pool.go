// Package pool keeps sandboxes created ahead of time, so a request takes a
// warm one instead of waiting for a create. Each sandbox serves one
// request and is deleted afterwards: nothing leaks between users.
package pool

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	sandbox "github.com/docker/sandbox-sdk/go"

	"github.com/docker/sandbox-sdk-samples/internal/sbx"
)

// Factory creates one sandbox for the pool.
type Factory func(ctx context.Context) (*sandbox.Sandbox, error)

// Pool holds up to Size ready sandboxes and refills itself in the background.
type Pool struct {
	create   Factory
	ready    chan *sandbox.Sandbox
	slots    chan struct{} // one token per sandbox the pool owes
	ctx      context.Context
	cancel   context.CancelFunc
	fillers  sync.WaitGroup
	discards sync.WaitGroup
}

// New starts a pool that keeps size sandboxes ready.
func New(size int, create Factory) *Pool {
	ctx, cancel := context.WithCancel(context.Background())
	p := &Pool{
		create: create,
		ready:  make(chan *sandbox.Sandbox, size),
		slots:  make(chan struct{}, size),
		ctx:    ctx,
		cancel: cancel,
	}
	for range size {
		p.slots <- struct{}{}
		p.fillers.Go(p.filler)
	}
	return p
}

// Ready is the number of sandboxes waiting to be taken.
func (p *Pool) Ready() int { return len(p.ready) }

// Acquire takes a ready sandbox, waiting for one if none is. The caller owns
// it and must hand it to Discard when done.
func (p *Pool) Acquire(ctx context.Context) (*sandbox.Sandbox, error) {
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case box, ok := <-p.ready:
			if !ok {
				return nil, errors.New("pool: closed")
			}
			p.slots <- struct{}{}
			// A sandbox can reach its deadline while it waits in the pool.
			if err := box.Refresh(ctx); err != nil || box.Status() != sandbox.SandboxStatusRunning {
				p.Discard(box)
				continue
			}
			return box, nil
		}
	}
}

// Discard deletes a sandbox taken with Acquire, in the background; Close
// waits for it.
func (p *Pool) Discard(box *sandbox.Sandbox) {
	p.discards.Go(func() {
		if err := sbx.Delete(p.ctx, box); err != nil {
			slog.Warn("pool: delete", "sandbox", box.ID(), "err", err)
		}
	})
}

// Close stops refilling and deletes every sandbox the pool still owns or
// was asked to discard. Call it after the last Acquire has returned.
func (p *Pool) Close() {
	p.cancel()
	p.fillers.Wait()
	close(p.ready)
	for box := range p.ready {
		p.Discard(box)
	}
	p.discards.Wait()
}

func (p *Pool) filler() {
	backoff := time.Second
	for {
		select {
		case <-p.ctx.Done():
			return
		case <-p.slots:
		}
		box, err := p.createDetached()
		if p.ctx.Err() != nil {
			// Closed while creating: what was created is ours to delete.
			if box != nil {
				p.Discard(box)
			}
			return
		}
		if err != nil {
			slog.Warn("pool: create", "err", err, "retry_in", backoff)
			p.slots <- struct{}{}
			select {
			case <-p.ctx.Done():
				return
			case <-time.After(backoff):
			}
			backoff = min(backoff*2, time.Minute)
			continue
		}
		backoff = time.Second
		p.ready <- box
	}
}

// createTimeout bounds one create, which Close waits for.
const createTimeout = 2 * time.Minute

// createDetached runs a create that Close does not cancel. A create
// cancelled half-way leaves the sandbox to a best-effort cleanup that may
// not finish before the program exits; letting it complete gives the pool a
// handle it can delete for certain.
func (p *Pool) createDetached() (*sandbox.Sandbox, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(p.ctx), createTimeout)
	defer cancel()
	return p.create(ctx)
}
