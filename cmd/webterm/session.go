package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/coder/websocket"
	sandbox "github.com/docker/sandbox-sdk/go"
	"golang.org/x/sync/errgroup"

	"github.com/docker/sandbox-sdk-samples/internal/ptysession"
	"github.com/docker/sandbox-sdk-samples/internal/sbx"
)

// Browser <-> server protocol, one WebSocket per terminal:
//
//	browser -> server  text   {"type":"hello"|"resize","rows":R,"cols":C}
//	browser -> server  binary keystrokes (stdin)
//	server -> browser  binary terminal output
//	server -> browser  text   {"type":"status","message":"..."} | {"type":"exit","code":N}
type clientMsg struct {
	Type string `json:"type"`
	Rows int    `json:"rows"`
	Cols int    `json:"cols"`
}

type serverMsg struct {
	Type    string `json:"type"`
	Message string `json:"message,omitempty"`
	Code    *int   `json:"code,omitempty"`
}

// session bridges one browser terminal to one shell in a sandbox.
type session struct {
	ws     *websocket.Conn
	client *sandbox.Client
	cfg    config
}

func (s *session) run(ctx context.Context) error {
	hello, err := s.readHello(ctx)
	if err != nil {
		return err
	}

	box, release, err := s.sandbox(ctx)
	if err != nil {
		s.status(ctx, "error: "+err.Error())
		return err
	}
	defer release()

	term, err := ptysession.Start(ctx, box.Command(s.cfg.shell[0], s.cfg.shell[1:]...), hello, sandbox.WithProcessTag("webterm"))
	if err != nil {
		s.status(ctx, "error: "+err.Error())
		return err
	}
	// The shell dies with the tab, also when this sandbox outlives the session.
	defer func() { _ = term.Close(ctx) }()

	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() error { return s.pumpOutput(ctx, term) })
	g.Go(func() error { return s.pumpInput(ctx, term) })
	err = g.Wait()
	if errors.Is(err, errExited) {
		return nil
	}
	return err
}

var errExited = errors.New("shell exited")

func (s *session) readHello(ctx context.Context) (sandbox.ProcessTerminalSize, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	_, data, err := s.ws.Read(ctx)
	if err != nil {
		return sandbox.ProcessTerminalSize{}, err
	}
	var m clientMsg
	if err := json.Unmarshal(data, &m); err != nil || m.Type != "hello" {
		return sandbox.ProcessTerminalSize{}, fmt.Errorf("expected hello, got %q", data)
	}
	return sandbox.ProcessTerminalSize{Rows: m.Rows, Cols: m.Cols}, nil
}

// sandbox returns the sandbox this session runs in and what to do with it
// afterwards: a shared one stays, a per-session one is deleted.
func (s *session) sandbox(ctx context.Context) (*sandbox.Sandbox, func(), error) {
	if s.cfg.sandboxID != "" {
		box, err := s.client.Sandboxes.Get(ctx, s.cfg.sandboxID)
		return box, func() {}, err
	}
	s.status(ctx, "creating a fresh sandbox…")
	start := time.Now()
	opts := []sandbox.CreateOption{sandbox.WithSpecTimeout(2 * time.Hour)}
	if s.cfg.kit != "" {
		opts = append(opts, sandbox.WithSpecKit(s.cfg.kit))
	}
	box, cleanup, err := sbx.Ephemeral(ctx, s.client, "webterm", sbx.UniqueName("webterm"), opts...)
	if err != nil {
		return nil, nil, err
	}
	slog.Info("session sandbox", "sandbox", box.ID())
	s.status(ctx, fmt.Sprintf("%s ready in %s; it is deleted when you close this tab", box.ID(), time.Since(start).Round(100*time.Millisecond)))
	return box, cleanup, nil
}

func (s *session) pumpOutput(ctx context.Context, term *ptysession.Session) error {
	for data, err := range term.Output() {
		if err != nil {
			return err
		}
		if err := s.ws.Write(ctx, websocket.MessageBinary, data); err != nil {
			return err
		}
	}
	exit, err := term.Wait()
	if err != nil {
		return err
	}
	_ = s.send(ctx, serverMsg{Type: "exit", Code: &exit.ExitCode})
	return errExited
}

func (s *session) pumpInput(ctx context.Context, term *ptysession.Session) error {
	for {
		typ, data, err := s.ws.Read(ctx)
		if err != nil {
			return err
		}
		if typ == websocket.MessageBinary {
			if _, err := term.Write(data); err != nil {
				return err
			}
			continue
		}
		var m clientMsg
		if json.Unmarshal(data, &m) == nil && m.Type == "resize" && m.Rows > 0 && m.Cols > 0 {
			if err := term.Resize(sandbox.ProcessTerminalSize{Rows: m.Rows, Cols: m.Cols}); err != nil {
				return err
			}
		}
	}
}

func (s *session) status(ctx context.Context, msg string) {
	_ = s.send(ctx, serverMsg{Type: "status", Message: msg})
}

func (s *session) send(ctx context.Context, m serverMsg) error {
	data, _ := json.Marshal(m)
	return s.ws.Write(ctx, websocket.MessageText, data)
}
