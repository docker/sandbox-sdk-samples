// Package services is Sandbox Studio's backend: one Wails service per
// domain (backend, sandboxes, terminals, files, processes, secrets, agent).
// Each exported method is callable from the frontend; long-lived streams
// (terminal output, agent progress, the sandbox list) are pushed as events.
// Services talk to the SDK and to the shared internal packages, never to
// the UI directly.
package services

import (
	"context"
	"errors"
	"sync"

	sandbox "github.com/docker/sandbox-sdk/go"

	"github.com/docker/sandbox-sdk-samples/internal/cli"
	"github.com/docker/sandbox-sdk-samples/internal/sbx"
)

// Emitter pushes an event to the frontend; the application's event manager
// is one.
type Emitter interface {
	Emit(name string, data ...any) bool
}

// Hub is what every service shares: the client of the backend in use
// (cloud or local), the sandbox handles already read from it, and the way
// to reach the frontend. The backend can change while the app runs: see
// Switch.
type Hub struct {
	emit Emitter

	mu         sync.Mutex
	target     sbx.Target
	client     *sandbox.Client
	generation uint64
	boxes      map[string]*sandbox.Sandbox
	onSwitch   []func()
}

// NewHub starts on target. Building its client can fail (no credentials,
// no daemon socket); the hub then has no client until a Switch succeeds,
// and calls fail with that error.
func NewHub(target sbx.Target) (*Hub, error) {
	h := &Hub{target: target, boxes: map[string]*sandbox.Sandbox{}}
	client, err := sbx.NewClientFor(target)
	h.client = client
	return h, err
}

// SetEmitter connects the hub to the frontend once the application exists.
func (h *Hub) SetEmitter(e Emitter) { h.emit = e }

func (h *Hub) Emit(name string, data any) {
	if h.emit != nil {
		h.emit.Emit(name, data)
	}
}

var errNoBackend = errors.New("no backend: pick Cloud or Local in the sidebar")

// Client returns the client of the backend in use.
func (h *Hub) Client() (*sandbox.Client, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.client == nil {
		return nil, errNoBackend
	}
	return h.client, nil
}

// clientAt returns the client with the generation it belongs to, for a
// reader that must not publish what it read once the backend changed.
func (h *Hub) clientAt() (*sandbox.Client, uint64, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.client == nil {
		return nil, h.generation, errNoBackend
	}
	return h.client, h.generation, nil
}

func (h *Hub) current(gen uint64) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.generation == gen
}

func (h *Hub) Target() sbx.Target {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.target
}

// OnSwitch registers what a service drops when the backend changes:
// whatever it holds belongs to the old one. Services call it from their
// constructor, so the frontend cannot.
func (h *Hub) OnSwitch(fn func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.onSwitch = append(h.onSwitch, fn)
}

// Switch makes client, for target, the backend in use, and has every
// service drop the state it held for the previous one.
func (h *Hub) Switch(target sbx.Target, client *sandbox.Client) {
	h.mu.Lock()
	h.target, h.client = target, client
	h.generation++
	h.boxes = map[string]*sandbox.Sandbox{}
	listeners := append([]func(){}, h.onSwitch...)
	h.mu.Unlock()
	for _, fn := range listeners {
		fn()
	}
}

// Sandbox returns a handle for id, reading it only the first time.
func (h *Hub) Sandbox(ctx context.Context, id string) (*sandbox.Sandbox, error) {
	client, gen, err := h.clientAt()
	if err != nil {
		return nil, err
	}
	h.mu.Lock()
	box, ok := h.boxes[id]
	h.mu.Unlock()
	if ok {
		return box, nil
	}
	box, err = client.Sandboxes.Get(ctx, id)
	if err != nil {
		return nil, uiError(err)
	}
	h.remember(gen, box)
	return box, nil
}

// remember caches handles read at generation gen, unless the backend
// changed since.
func (h *Hub) remember(gen uint64, boxes ...*sandbox.Sandbox) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if gen != h.generation {
		return
	}
	for _, b := range boxes {
		h.boxes[b.ID()] = b
	}
}

func (h *Hub) forget(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.boxes, id)
}

// uiError turns an SDK error into one whose message says what to fix: the
// frontend only sees the message.
func uiError(err error) error {
	if err == nil || errors.Is(err, context.Canceled) {
		return err
	}
	return errors.New(cli.Describe(err))
}

func (h *Hub) generationNow() uint64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.generation
}
