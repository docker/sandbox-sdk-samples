package workbench

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/docker/sandbox-sdk-samples/internal/sbx"
	sandbox "github.com/docker/sandbox-sdk/go"
)

// Workbench holds the projects and their sessions, on Docker's cloud and on this machine.
type Workbench struct {
	store *Store
	obs   Observer

	mu       sync.Mutex
	target   sbx.Target
	clients  map[sbx.Target]*sandbox.Client
	sessions map[string]*Session
}

// New opens a workbench on the store; new sessions run on target.
func New(store *Store, obs Observer, target sbx.Target) *Workbench {
	return &Workbench{store: store, obs: obs, target: target, clients: map[sbx.Target]*sandbox.Client{}, sessions: map[string]*Session{}}
}

// ProjectView is a project with its sessions, newest first.
type ProjectView struct {
	Project
	Sessions []State `json:"sessions"`
}

// TargetStatus says whether a target answers, and why not.
type TargetStatus struct {
	Target    string `json:"target"`
	Available bool   `json:"available"`
	Error     string `json:"error,omitempty"`
}

// Target is where new sessions run.
func (w *Workbench) Target() sbx.Target {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.target
}

// SetTarget changes where new sessions run; existing sessions stay where they are.
func (w *Workbench) SetTarget(t sbx.Target) error {
	if t != sbx.Cloud && t != sbx.Local {
		return fmt.Errorf("unknown target %q", t)
	}
	w.mu.Lock()
	w.target = t
	w.mu.Unlock()
	return nil
}

// CheckTarget asks a target what it serves, which also proves the credentials or socket work.
func (w *Workbench) CheckTarget(ctx context.Context, t sbx.Target) TargetStatus {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	st := TargetStatus{Target: string(t)}
	client, err := w.client(t)
	if err == nil {
		var f sandbox.Features
		if f, err = client.Features.Get(ctx); err == nil && !f.Actions["kit.resolve"].Served {
			err = errors.New("it does not serve the sandbox API; enable it in the daemon's settings")
		}
	}
	if err != nil {
		st.Error = describe(err)
		var apiErr *sandbox.Error
		if errors.As(err, &apiErr) && apiErr.StatusCode == 404 {
			st.Error = "the daemon does not serve the sandbox API; enable it in its settings"
		}
		return st
	}
	st.Available = true
	return st
}

func (w *Workbench) client(t sbx.Target) (*sandbox.Client, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if c, ok := w.clients[t]; ok {
		return c, nil
	}
	c, err := sbx.NewClientFor(t)
	if err != nil {
		return nil, err
	}
	w.clients[t] = c
	return c, nil
}

// Projects lists every project with its sessions.
func (w *Workbench) Projects() []ProjectView {
	records := w.store.Sessions()
	var out []ProjectView
	for _, p := range w.store.Projects() {
		v := ProjectView{Project: p, Sessions: []State{}}
		for _, r := range records {
			if r.ProjectID != p.ID {
				continue
			}
			if s, err := w.session(r.ID); err == nil {
				v.Sessions = append(v.Sessions, s.State())
			}
		}
		out = append(out, v)
	}
	return out
}

// AddRepo adds a project for a GitHub repository, given as owner/name or a URL.
func (w *Workbench) AddRepo(repo, ref string) (Project, error) {
	name, err := ParseRepo(repo)
	if err != nil {
		return Project{}, err
	}
	return w.store.AddProject(Project{Repo: name, Ref: ref})
}

// AddFolder adds a project for a local checkout of a GitHub repository.
func (w *Workbench) AddFolder(ctx context.Context, dir string) (Project, error) {
	p, err := ProjectFromFolder(ctx, dir)
	if err != nil {
		return Project{}, err
	}
	return w.store.AddProject(p)
}

// RemoveProject forgets a project and deletes the sandboxes of its sessions.
func (w *Workbench) RemoveProject(ctx context.Context, id string) error {
	for _, r := range w.store.Sessions() {
		if r.ProjectID == id {
			_ = w.DeleteSession(ctx, r.ID)
		}
	}
	_, err := w.store.RemoveProject(id)
	return err
}

// CreateSession starts an agent on a project, on the current target. It returns at once;
// the session's progress arrives through the observer.
func (w *Workbench) CreateSession(projectID, agentID string) (State, error) {
	project, err := w.store.Project(projectID)
	if err != nil {
		return State{}, err
	}
	agent, ok := AgentByID(agentID)
	if !ok {
		return State{}, fmt.Errorf("unknown agent %q", agentID)
	}
	target := w.Target()
	client, err := w.client(target)
	if err != nil {
		return State{}, err
	}
	rec := SessionRecord{ID: newID(), ProjectID: projectID, AgentID: agentID, Target: string(target), CreatedAt: time.Now()}
	if err := w.store.PutSession(rec); err != nil {
		return State{}, err
	}
	s := newSession(rec, agent, project, client, w.store, w.obs)
	w.mu.Lock()
	w.sessions[rec.ID] = s
	w.mu.Unlock()
	go s.start(context.Background(), target)
	return s.State(), nil
}

// Open returns a session and its transcript, reconnecting it in the background when it is
// not connected.
func (w *Workbench) Open(id string) (State, []Item, error) {
	s, err := w.session(id)
	if err != nil {
		return State{}, nil, err
	}
	st := s.State()
	if st.Status == StatusIdle || st.Status == StatusDisconnected {
		go s.resume(context.Background())
	}
	return st, s.Items(), nil
}

// Prompt sends a message to a session, reconnecting it first when it lost its agent.
func (w *Workbench) Prompt(id, text string) error {
	s, err := w.session(id)
	if err != nil {
		return err
	}
	if err := s.Prompt(text); err == nil || s.State().Status != StatusDisconnected {
		return err
	}
	s.resume(context.Background())
	return s.Prompt(text)
}

// Do runs fn on a session.
func (w *Workbench) Do(id string, fn func(*Session) error) error {
	s, err := w.session(id)
	if err != nil {
		return err
	}
	return fn(s)
}

// DeleteSession closes a session, deletes its sandbox and forgets it.
func (w *Workbench) DeleteSession(ctx context.Context, id string) error {
	s, err := w.session(id)
	if err != nil {
		return err
	}
	err = s.Delete(ctx)
	if errors.Is(err, sandbox.ErrNotFound) {
		err = nil
	}
	w.mu.Lock()
	delete(w.sessions, id)
	w.mu.Unlock()
	if serr := w.store.DeleteSession(id); err == nil {
		err = serr
	}
	return err
}

// Shutdown closes every agent; the sandboxes stay, so the sessions resume next time.
func (w *Workbench) Shutdown() {
	w.mu.Lock()
	sessions := make([]*Session, 0, len(w.sessions))
	for _, s := range w.sessions {
		sessions = append(sessions, s)
	}
	w.mu.Unlock()
	var wg sync.WaitGroup
	for _, s := range sessions {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.Close()
		}()
	}
	wg.Wait()
}

// session returns the live session, building it from its record the first time.
func (w *Workbench) session(id string) (*Session, error) {
	w.mu.Lock()
	s, ok := w.sessions[id]
	w.mu.Unlock()
	if ok {
		return s, nil
	}
	rec, err := w.store.Session(id)
	if err != nil {
		return nil, err
	}
	project, err := w.store.Project(rec.ProjectID)
	if err != nil {
		return nil, err
	}
	agent, ok := AgentByID(rec.AgentID)
	if !ok {
		return nil, fmt.Errorf("unknown agent %q", rec.AgentID)
	}
	target := sbx.Target(rec.Target)
	if target == "" {
		target = sbx.Cloud
	}
	client, err := w.client(target)
	if err != nil {
		return nil, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if s, ok := w.sessions[id]; ok {
		return s, nil
	}
	s = newSession(rec, agent, project, client, w.store, w.obs)
	if rec.SandboxID == "" {
		s.st.Status, s.st.Error = StatusFailed, "its sandbox was never created"
	}
	w.sessions[id] = s
	return s, nil
}
