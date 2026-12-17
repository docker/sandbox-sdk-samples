package services

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"sync"

	sandbox "github.com/docker/sandbox-sdk/go"
	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/docker/sandbox-sdk-samples/internal/ptysession"
)

// TerminalService runs shells on pseudo-terminals in sandboxes. Keystrokes
// come in through Write; output goes out as EventTerminalOutput.
type TerminalService struct {
	hub *Hub
	ctx context.Context

	mu    sync.Mutex
	terms map[string]*terminal
}

type terminal struct {
	info    TerminalInfo
	session *ptysession.Session
	cancel  context.CancelFunc
}

// TerminalInfo describes an open terminal, so a reloaded frontend can take
// its terminals back instead of leaving shells running unseen.
type TerminalInfo struct {
	ID        string `json:"id"`
	SandboxID string `json:"sandbox_id"`
	Title     string `json:"title"`
}

func NewTerminalService(hub *Hub) *TerminalService {
	s := &TerminalService{hub: hub, terms: map[string]*terminal{}}
	hub.OnSwitch(func() { _ = s.ServiceShutdown() }) // the old backend's shells
	return s
}

func (s *TerminalService) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	s.ctx = ctx
	return nil
}

// ServiceShutdown hangs up every shell, so none outlives the app.
func (s *TerminalService) ServiceShutdown() error {
	s.mu.Lock()
	terms := s.terms
	s.terms = map[string]*terminal{}
	s.mu.Unlock()
	var wg sync.WaitGroup
	for _, t := range terms {
		wg.Go(func() { s.closeTerm(t) })
	}
	wg.Wait()
	return nil
}

// Open starts a login shell in the sandbox at the given size. Its session
// lives until Close or the app quits, not until this call returns.
func (s *TerminalService) Open(ctx context.Context, sandboxID, title string, rows, cols int) (TerminalInfo, error) {
	box, err := s.hub.Sandbox(ctx, sandboxID)
	if err != nil {
		return TerminalInfo{}, err
	}
	termCtx, cancel := context.WithCancel(s.ctx)
	session, err := ptysession.Start(termCtx, box.Command("bash", "-l"),
		sandbox.ProcessTerminalSize{Rows: rows, Cols: cols}, sandbox.WithProcessTag("terminal"), sandbox.WithProcessLabel(title+" (terminal)"))
	if err != nil {
		cancel()
		return TerminalInfo{}, uiError(err)
	}
	info := TerminalInfo{ID: newID(), SandboxID: sandboxID, Title: title}
	s.mu.Lock()
	s.terms[info.ID] = &terminal{info: info, session: session, cancel: cancel}
	s.mu.Unlock()
	go s.pump(info.ID, session)
	return info, nil
}

// List returns the open terminals.
func (s *TerminalService) List() []TerminalInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]TerminalInfo, 0, len(s.terms))
	for _, t := range s.terms {
		out = append(out, t.info)
	}
	slices.SortFunc(out, func(a, b TerminalInfo) int { return strings.Compare(a.Title, b.Title) })
	return out
}

func (s *TerminalService) pump(id string, session *ptysession.Session) {
	for data, err := range session.Output() {
		if err != nil {
			s.exited(id, -1, err)
			return
		}
		s.hub.Emit(EventTerminalOutput, TerminalOutput{ID: id, Data: base64.StdEncoding.EncodeToString(data)})
	}
	exit, err := session.Wait()
	s.exited(id, exit.ExitCode, err)
}

func (s *TerminalService) exited(id string, code int, err error) {
	ev := TerminalExit{ID: id, ExitCode: code}
	if err != nil && !errors.Is(err, context.Canceled) {
		ev.Error = uiError(err).Error()
	}
	s.hub.Emit(EventTerminalExit, ev)
	s.mu.Lock()
	t, ok := s.terms[id]
	delete(s.terms, id)
	s.mu.Unlock()
	if ok {
		t.cancel()
	}
}

// Write sends keystrokes to a terminal.
func (s *TerminalService) Write(id, data string) error {
	t, err := s.get(id)
	if err != nil {
		return err
	}
	_, err = t.session.Write([]byte(data))
	return uiError(err)
}

func (s *TerminalService) Resize(id string, rows, cols int) error {
	t, err := s.get(id)
	if err != nil {
		return err
	}
	return uiError(t.session.Resize(sandbox.ProcessTerminalSize{Rows: rows, Cols: cols}))
}

// Close hangs up a terminal's shell.
func (s *TerminalService) Close(id string) {
	s.mu.Lock()
	t, ok := s.terms[id]
	delete(s.terms, id)
	s.mu.Unlock()
	if ok {
		s.closeTerm(t)
	}
}

func (s *TerminalService) closeTerm(t *terminal) {
	_ = t.session.Close(s.ctx)
	t.cancel()
}

func (s *TerminalService) get(id string) (*terminal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.terms[id]
	if !ok {
		return nil, errors.New("terminal closed")
	}
	return t, nil
}

func newID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
