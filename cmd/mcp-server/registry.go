package main

import (
	"context"
	"log/slog"
	"sync"
	"time"

	sandbox "github.com/docker/sandbox-sdk/go"

	"github.com/docker/sandbox-sdk-samples/internal/sbx"
)

// registry caches sandbox handles by id, so a tool call does not read the
// sandbox again, and remembers which ones this server created.
type registry struct {
	client *sandbox.Client
	mu     sync.Mutex
	boxes  map[string]*sandbox.Sandbox
	owned  map[string]bool
}

func newRegistry(c *sandbox.Client) *registry {
	return &registry{client: c, boxes: map[string]*sandbox.Sandbox{}, owned: map[string]bool{}}
}

func (r *registry) create(ctx context.Context, name string) (*sandbox.Sandbox, error) {
	if name == "" {
		name = sbx.UniqueName("mcp")
	}
	box, err := r.client.Sandboxes.Create(ctx, append([]sandbox.CreateOption{sbx.AppLabels("mcp-server"), sandbox.WithSpecTimeout(2 * time.Hour)}, sandbox.WithCreateDisplayName(name))...)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.boxes[box.ID()], r.owned[box.ID()] = box, true
	return box, nil
}

func (r *registry) get(ctx context.Context, id string) (*sandbox.Sandbox, error) {
	r.mu.Lock()
	box, ok := r.boxes[id]
	r.mu.Unlock()
	if ok {
		return box, nil
	}
	box, err := r.client.Sandboxes.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.boxes[id] = box
	return box, nil
}

func (r *registry) delete(ctx context.Context, id string) error {
	if err := r.client.Sandboxes.Delete(ctx, id); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.boxes, id)
	delete(r.owned, id)
	return nil
}

func (r *registry) deleteOwned(ctx context.Context) {
	r.mu.Lock()
	ids := make([]string, 0, len(r.owned))
	for id := range r.owned {
		ids = append(ids, id)
	}
	r.mu.Unlock()
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Go(func() {
			if err := sbx.Delete(ctx, r.boxes[id]); err != nil {
				slog.Warn("delete", "sandbox", id, "err", err)
			}
		})
	}
	wg.Wait()
}
