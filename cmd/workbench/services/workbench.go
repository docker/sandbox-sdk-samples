// Package services binds the workbench to the Wails frontend.
package services

import (
	"context"

	"github.com/docker/sandbox-sdk-samples/internal/sbx"
	"github.com/docker/sandbox-sdk-samples/internal/workbench"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// Events the frontend listens to.
const (
	EventSession = "workbench:session"
	EventItems   = "workbench:items"
	EventReset   = "workbench:reset"
)

// ItemsPayload is items of a session that were created or changed.
type ItemsPayload struct {
	SessionID string           `json:"sessionId"`
	Items     []workbench.Item `json:"items"`
}

func init() {
	application.RegisterEvent[workbench.State](EventSession)
	application.RegisterEvent[ItemsPayload](EventItems)
	application.RegisterEvent[ItemsPayload](EventReset)
}

// Observer forwards the workbench's changes to the frontend.
type Observer struct{}

func emit(name string, data any) {
	if app := application.Get(); app != nil {
		app.Event.Emit(name, data)
	}
}

func (Observer) SessionChanged(s workbench.State) { emit(EventSession, s) }

func (Observer) ItemsChanged(id string, items []workbench.Item) {
	emit(EventItems, ItemsPayload{SessionID: id, Items: items})
}

func (Observer) TranscriptReset(id string, items []workbench.Item) {
	if items == nil {
		items = []workbench.Item{}
	}
	emit(EventReset, ItemsPayload{SessionID: id, Items: items})
}

// WorkbenchService is everything the frontend can ask of the workbench.
type WorkbenchService struct {
	wb *workbench.Workbench
}

// NewWorkbenchService serves wb.
func NewWorkbenchService(wb *workbench.Workbench) *WorkbenchService {
	return &WorkbenchService{wb: wb}
}

// Agents lists the agents a session can run.
func (s *WorkbenchService) Agents() []workbench.Agent { return workbench.Agents() }

// Target is where new sessions run: cloud or local.
func (s *WorkbenchService) Target() string { return string(s.wb.Target()) }

// SetTarget changes where new sessions run.
func (s *WorkbenchService) SetTarget(target string) error {
	return s.wb.SetTarget(sbx.Target(target))
}

// CheckTarget says whether a target answers.
func (s *WorkbenchService) CheckTarget(ctx context.Context, target string) workbench.TargetStatus {
	return s.wb.CheckTarget(ctx, sbx.Target(target))
}

// Projects lists the projects with their sessions.
func (s *WorkbenchService) Projects() []workbench.ProjectView {
	if p := s.wb.Projects(); p != nil {
		return p
	}
	return []workbench.ProjectView{}
}

// AddRepo adds a GitHub repository as a project.
func (s *WorkbenchService) AddRepo(repo, ref string) (workbench.Project, error) {
	return s.wb.AddRepo(repo, ref)
}

// AddFolder asks for a local checkout of a GitHub repository and adds it. A zero project means
// the person cancelled.
func (s *WorkbenchService) AddFolder(ctx context.Context) (workbench.Project, error) {
	dir, err := application.Get().Dialog.OpenFile().
		CanChooseDirectories(true).
		CanChooseFiles(false).
		SetTitle("Choose a local checkout of a GitHub repository").
		PromptForSingleSelection()
	if err != nil || dir == "" {
		return workbench.Project{}, err
	}
	return s.wb.AddFolder(ctx, dir)
}

// RemoveProject forgets a project and deletes its sessions' sandboxes.
func (s *WorkbenchService) RemoveProject(ctx context.Context, id string) error {
	return s.wb.RemoveProject(ctx, id)
}

// CreateSession starts an agent on a project.
func (s *WorkbenchService) CreateSession(projectID, agentID string) (workbench.State, error) {
	return s.wb.CreateSession(projectID, agentID)
}

// SessionView is a session with its transcript.
type SessionView struct {
	State workbench.State  `json:"state"`
	Items []workbench.Item `json:"items"`
}

// OpenSession returns a session and its transcript, reconnecting it when needed.
func (s *WorkbenchService) OpenSession(id string) (SessionView, error) {
	st, items, err := s.wb.Open(id)
	if items == nil {
		items = []workbench.Item{}
	}
	return SessionView{State: st, Items: items}, err
}

// Prompt sends a message to a session's agent.
func (s *WorkbenchService) Prompt(id, text string) error { return s.wb.Prompt(id, text) }

// Cancel stops the running turn.
func (s *WorkbenchService) Cancel(id string) error {
	return s.wb.Do(id, (*workbench.Session).Cancel)
}

// SetMode switches the agent's mode.
func (s *WorkbenchService) SetMode(id, mode string) error {
	return s.wb.Do(id, func(ss *workbench.Session) error { return ss.SetMode(mode) })
}

// SetOption changes one of the agent's options.
func (s *WorkbenchService) SetOption(id, option, value string) error {
	return s.wb.Do(id, func(ss *workbench.Session) error { return ss.SetOption(option, value) })
}

// Answer answers a permission request.
func (s *WorkbenchService) Answer(id, itemID, optionID string) error {
	return s.wb.Do(id, func(ss *workbench.Session) error { return ss.Answer(itemID, optionID) })
}

// Diff reads what a session changed.
func (s *WorkbenchService) Diff(ctx context.Context, id string) (workbench.Diff, error) {
	var d workbench.Diff
	err := s.wb.Do(id, func(ss *workbench.Session) (err error) {
		d, err = ss.Diff(ctx)
		return err
	})
	return d, err
}

// Apply applies a session's changes to the project's local checkout.
func (s *WorkbenchService) Apply(ctx context.Context, id string) error {
	return s.wb.Do(id, func(ss *workbench.Session) error { return ss.Apply(ctx) })
}

// DeleteSession deletes a session and its sandbox.
func (s *WorkbenchService) DeleteSession(ctx context.Context, id string) error {
	return s.wb.DeleteSession(ctx, id)
}

// ServiceShutdown closes every agent; sandboxes stay for next time.
func (s *WorkbenchService) ServiceShutdown() error {
	s.wb.Shutdown()
	return nil
}
