package services

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"reflect"
	"slices"
	"sync"
	"time"

	sandbox "github.com/docker/sandbox-sdk/go"
	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/docker/sandbox-sdk-samples/internal/remote"
	"github.com/docker/sandbox-sdk-samples/internal/sbx"
)

const watchEvery = 3 * time.Second

type SandboxSummary struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Status    string    `json:"status"`
	Kits      []string  `json:"kits"`
	CreatedAt time.Time `json:"created_at"`
}

type KitView struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	Ref  string `json:"ref"`
}

type BindingView struct {
	Target     string `json:"target"` // service of a credential, path of a volume
	Source     string `json:"source"` // secret id, volume id
	Outcome    string `json:"outcome"`
	DeclaredBy string `json:"declared_by"`
}

type SandboxDetail struct {
	SandboxSummary
	ImageRef    string            `json:"image_ref"`
	OnTimeout   string            `json:"on_timeout"`
	Labels      map[string]string `json:"labels"`
	Environment map[string]string `json:"environment"`
	KitDetails  []KitView         `json:"kit_details"`
	Credentials []BindingView     `json:"credentials"`
	Volumes     []BindingView     `json:"volumes"`
	Failure     string            `json:"failure,omitempty"`
}

type KitSpec struct {
	Ref  string            `json:"ref"`
	Args map[string]string `json:"args"`
}

type CreateRequest struct {
	Name           string            `json:"name"`
	Kits           []KitSpec         `json:"kits"`
	TimeoutMinutes int               `json:"timeout_minutes"`
	Environment    map[string]string `json:"environment"`
}

type ExecResult struct {
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr"`
	ExitCode   int    `json:"exit_code"`
	Incomplete bool   `json:"incomplete"`
	DurationMS int64  `json:"duration_ms"`
}

// SandboxService manages the sandboxes and keeps the frontend's list
// current: a watcher reads it every few seconds and pushes it when it
// changed.
type SandboxService struct {
	hub *Hub

	mu        sync.Mutex
	last      []SandboxSummary
	listeners []func([]SandboxSummary)
	poke      chan struct{}
}

// NewSandboxService takes the Go-side listeners of the list, such as the
// menu bar icon; the frontend gets EventSandboxes.
func NewSandboxService(hub *Hub, listeners ...func([]SandboxSummary)) *SandboxService {
	s := &SandboxService{hub: hub, poke: make(chan struct{}, 1), listeners: listeners}
	// Another backend has other sandboxes: forget the list and read the
	// new one now.
	hub.OnSwitch(func() {
		s.mu.Lock()
		s.last = nil
		s.mu.Unlock()
		s.publish(s.hub.generationNow(), []SandboxSummary{})
		s.refreshSoon()
	})
	return s
}

func (s *SandboxService) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	go s.watch(ctx)
	return nil
}

func (s *SandboxService) watch(ctx context.Context) {
	t := time.NewTicker(watchEvery)
	defer t.Stop()
	for {
		if list, gen, err := s.read(ctx); err == nil {
			s.publish(gen, list)
		} else if ctx.Err() == nil && !errors.Is(err, errNoBackend) {
			slog.Warn("watch sandboxes", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.poke:
		}
	}
}

// refreshSoon makes the watcher read the list now, after an action.
func (s *SandboxService) refreshSoon() {
	select {
	case s.poke <- struct{}{}:
	default:
	}
}

// read lists the sandboxes, with the backend generation it read them from.
func (s *SandboxService) read(ctx context.Context) ([]SandboxSummary, uint64, error) {
	client, gen, err := s.hub.clientAt()
	if err != nil {
		return nil, gen, err
	}
	list := []SandboxSummary{}
	for box, err := range client.Sandboxes.List(ctx, sandbox.ListSandboxesOptions{OrderBy: sandbox.SandboxOrderCreatedAtDesc}) {
		if err != nil {
			return nil, gen, err
		}
		list = append(list, summarize(box.Info()))
	}
	return list, gen, nil
}

// publish pushes a list read at generation gen, unless the backend changed
// while it was being read: that list belongs to the old one.
func (s *SandboxService) publish(gen uint64, list []SandboxSummary) {
	s.mu.Lock()
	if !s.hub.current(gen) || reflect.DeepEqual(list, s.last) {
		s.mu.Unlock()
		return
	}
	s.last = list
	listeners := slices.Clone(s.listeners)
	s.mu.Unlock()

	s.hub.Emit(EventSandboxes, list)
	for _, fn := range listeners {
		fn(list)
	}
}

// List returns the last list read, reading it when none was yet.
func (s *SandboxService) List(ctx context.Context) ([]SandboxSummary, error) {
	s.mu.Lock()
	last := s.last
	s.mu.Unlock()
	if last != nil {
		return last, nil
	}
	list, gen, err := s.read(ctx)
	if err != nil {
		return nil, uiError(err)
	}
	s.publish(gen, list)
	return list, nil
}

// Get reads one sandbox in full: labels, environment and bindings, which a
// list does not carry.
func (s *SandboxService) Get(ctx context.Context, id string) (SandboxDetail, error) {
	client, gen, err := s.hub.clientAt()
	if err != nil {
		return SandboxDetail{}, err
	}
	box, err := client.Sandboxes.Get(ctx, id)
	if err != nil {
		return SandboxDetail{}, uiError(err)
	}
	s.hub.remember(gen, box)
	return detail(box.Info()), nil
}

func (s *SandboxService) Create(ctx context.Context, req CreateRequest) (SandboxSummary, error) {
	opts := []sandbox.CreateOption{sbx.AppLabels("studio"), specOf(req.Kits), sandbox.WithCreateDisplayName(req.Name)}
	if req.TimeoutMinutes > 0 {
		opts = append(opts, sandbox.WithSpecTimeout(time.Duration(req.TimeoutMinutes)*time.Minute))
	}
	if len(req.Environment) > 0 {
		opts = append(opts, sandbox.WithSpecEnvironment(req.Environment))
	}
	client, gen, err := s.hub.clientAt()
	if err != nil {
		return SandboxSummary{}, err
	}
	box, err := client.Sandboxes.Create(ctx, opts...)
	if err != nil {
		return SandboxSummary{}, uiError(err)
	}
	s.hub.remember(gen, box)
	s.refreshSoon()
	return summarize(box.Info()), nil
}

func (s *SandboxService) Start(ctx context.Context, id string) error {
	return s.act(ctx, id, func(b *sandbox.Sandbox) error { return b.Start(ctx) })
}

func (s *SandboxService) Stop(ctx context.Context, id string) error {
	return s.act(ctx, id, func(b *sandbox.Sandbox) error { return b.Stop(ctx) })
}

func (s *SandboxService) Rename(ctx context.Context, id, name string) error {
	return s.act(ctx, id, func(b *sandbox.Sandbox) error {
		return b.Update(ctx, sandbox.SandboxPatch{DisplayName: name})
	})
}

func (s *SandboxService) RenewTimeout(ctx context.Context, id string, minutes int) error {
	if minutes <= 0 {
		return errors.New("the timeout must be positive")
	}
	return s.act(ctx, id, func(b *sandbox.Sandbox) error { return b.RenewTimeout(ctx, time.Duration(minutes)*time.Minute) })
}

func (s *SandboxService) Delete(ctx context.Context, id string) error {
	client, err := s.hub.Client()
	if err != nil {
		return err
	}
	err = client.Sandboxes.Delete(ctx, id)
	s.hub.forget(id)
	s.refreshSoon()
	return uiError(err)
}

// Exec runs a short command and returns its output.
func (s *SandboxService) Exec(ctx context.Context, id, command string) (ExecResult, error) {
	box, err := s.hub.Sandbox(ctx, id)
	if err != nil {
		return ExecResult{}, err
	}
	start := time.Now()
	res, err := remote.CaptureOutput(ctx, box.Command("bash", "-lc", command), remote.MaxCapturedOutput)
	if err != nil {
		return ExecResult{}, uiError(err)
	}
	return ExecResult{
		Stdout: string(res.Stdout), Stderr: string(res.Stderr), ExitCode: res.ExitCode,
		Incomplete: res.Truncated, DurationMS: time.Since(start).Milliseconds(),
	}, nil
}

func (s *SandboxService) act(ctx context.Context, id string, fn func(*sandbox.Sandbox) error) error {
	box, err := s.hub.Sandbox(ctx, id)
	if err != nil {
		return err
	}
	err = fn(box)
	s.refreshSoon()
	return uiError(err)
}

func specOf(kits []KitSpec) sandbox.SandboxSpec {
	opts := make([]sandbox.SpecOption, 0, len(kits))
	for _, k := range kits {
		if k.Ref != "" {
			opts = append(opts, sandbox.WithSpecKitArgs(k.Ref, k.Args))
		}
	}
	return sandbox.NewSpec(opts...)
}

func summarize(info sandbox.SandboxInfo) SandboxSummary {
	kits := make([]string, 0, len(info.Kits))
	for _, k := range info.Kits {
		kits = append(kits, k.Name)
	}
	return SandboxSummary{ID: info.ID, Name: info.DisplayName, Status: string(info.Status), Kits: kits, CreatedAt: info.CreatedAt}
}

func detail(info sandbox.SandboxInfo) SandboxDetail {
	d := SandboxDetail{
		SandboxSummary: summarize(info),
		ImageRef:       info.ImageRef,
		OnTimeout:      string(info.OnTimeout),
		Labels:         nonNil(info.Labels),
		Environment:    nonNil(info.Environment),
		KitDetails:     []KitView{},
		Credentials:    []BindingView{},
		Volumes:        []BindingView{},
	}
	for _, k := range info.Kits {
		d.KitDetails = append(d.KitDetails, KitView{Name: k.Name, Kind: string(k.Kind), Ref: k.Ref})
	}
	for _, c := range info.Bindings.Credentials {
		d.Credentials = append(d.Credentials, BindingView{Target: c.Service, Source: c.SecretID, Outcome: string(c.Outcome), DeclaredBy: c.DeclaredBy})
	}
	for _, v := range info.Bindings.Volumes {
		d.Volumes = append(d.Volumes, BindingView{Target: v.Path, Source: v.VolumeID, Outcome: string(v.Outcome), DeclaredBy: v.DeclaredBy})
	}
	if info.Failure != nil {
		d.Failure = info.Failure.Reason + ": " + info.Failure.Message
	}
	return d
}

func nonNil(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return maps.Clone(m)
}
