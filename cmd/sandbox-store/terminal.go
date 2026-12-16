package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/coder/websocket"
	sandbox "github.com/docker/sandbox-sdk/go"
)

type terminalEvent struct {
	Type     string `json:"type"`
	Message  string `json:"message,omitempty"`
	ExitCode *int   `json:"exit_code,omitempty"`
	Rows     int    `json:"rows,omitempty"`
	Cols     int    `json:"cols,omitempty"`
}

func (s *store) terminal(w http.ResponseWriter, r *http.Request) {
	// Require a WebSocket before touching any sandbox or starting a process.
	if r.Header.Get("Upgrade") != "websocket" {
		replyError(w, http.StatusBadRequest, "Open the session from the workbench.")
		return
	}
	k, name, client := s.routeTarget(w, r)
	if client == nil {
		return
	}
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ws.SetReadLimit(128 << 10)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	key := k.ID + "/" + name
	s.mu.Lock()
	existing, found := s.wallet.Runs[key]
	switch {
	case !found:
		s.mu.Unlock()
		_ = sendEvent(ctx, ws, terminalEvent{Type: "error", Message: "Launch this sandbox before opening a session."})
		return
	case s.busy[key] || s.attached[key]:
		s.mu.Unlock()
		_ = sendEvent(ctx, ws, terminalEvent{Type: "error", Message: "This sandbox is busy or has a session open in another tab."})
		return
	}
	s.busy[key], s.attached[key] = true, true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.attached, key)
		s.mu.Unlock()
	}()

	initial, err := readSize(ctx, ws)
	if err != nil {
		s.endOperation(key)
		_ = sendEvent(ctx, ws, terminalEvent{Type: "error", Message: err.Error()})
		return
	}
	setup, done := context.WithTimeout(ctx, 90*time.Second)
	process, err := s.sessionProcess(setup, client, k, key, existing, initial, r.URL.Query().Get("new") == "1")
	done()
	s.endOperation(key)
	if err != nil {
		_ = sendEvent(ctx, ws, terminalEvent{Type: "error", Message: err.Error()})
		return
	}

	attachment, err := process.Attach(ctx)
	if err != nil {
		_ = sendEvent(ctx, ws, terminalEvent{Type: "error", Message: err.Error()})
		return
	}
	defer attachment.Close()
	_ = attachment.Resize(initial)
	if err := sendEvent(ctx, ws, terminalEvent{Type: "ready"}); err != nil {
		return
	}

	go terminalInput(ctx, cancel, ws, attachment)
	for chunk, err := range attachment.OutputChunked() {
		if err != nil {
			_ = sendEvent(ctx, ws, terminalEvent{Type: "error", Message: err.Error()})
			return
		}
		if err := socketWrite(ctx, ws, websocket.MessageBinary, chunk.Data); err != nil {
			return
		}
	}
	exit, err := attachment.Wait()
	if err != nil {
		_ = sendEvent(ctx, ws, terminalEvent{Type: "error", Message: err.Error()})
		return
	}
	_ = sendEvent(ctx, ws, terminalEvent{Type: "exit", ExitCode: &exit.ExitCode, Message: exit.Reason})
	_ = ws.Close(websocket.StatusNormalClosure, "session ended")
}

func (s *store) sessionProcess(ctx context.Context, client *sandbox.Client, k kit, key string, existing run, size sandbox.ProcessTerminalSize, fresh bool) (*sandbox.Process, error) {
	box, err := client.Sandboxes.Get(ctx, existing.SandboxID)
	if err != nil {
		return nil, fmt.Errorf("open sandbox (end the run and launch again if it expired): %w", err)
	}
	if box.Status() == sandbox.SandboxStatusStopped {
		if err := box.Start(ctx); err != nil {
			return nil, fmt.Errorf("start the stopped sandbox: %w", err)
		}
	}
	if existing.ProcessID != "" {
		process, err := box.Process(ctx, existing.ProcessID)
		switch {
		case err == nil && (!fresh || process.Status() != sandbox.ProcessStatusExited):
			return process, nil
		case err != nil && !errors.Is(err, sandbox.ErrNotFound):
			return nil, err
		}
	}

	process, err := startKitProcess(ctx, client, box, k, existing.Target, size)
	if err != nil {
		return nil, fmt.Errorf("start the %s kit command: %w", k.Name, err)
	}

	s.mu.Lock()
	err = s.change(func(next *wallet) {
		existing.ProcessID = process.ID()
		next.Runs[key] = existing
	})
	s.mu.Unlock()
	if err != nil {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if signalErr := process.Signal(cleanup, sandbox.SignalTerm); signalErr != nil {
			log.Printf("stop process %s after wallet write failure: %v", process.ID(), signalErr)
		}
		return nil, fmt.Errorf("save session: %w", err)
	}
	return process, nil
}

func startKitProcess(ctx context.Context, client *sandbox.Client, box *sandbox.Sandbox, k kit, target string, size sandbox.ProcessTerminalSize) (*sandbox.Process, error) {
	pty := sandbox.WithProcessPTY(size)
	if target == "local" {
		return box.Command("/bin/sh", "-c", localKitLauncher, "sbx-agent", "/usr/local/lib/sandbox/start-agent").Start(ctx, pty)
	}

	commands, err := box.KitCommands(ctx)
	if errors.Is(err, sandbox.ErrConflict) {
		composition, resolveErr := client.Kits.Resolve(ctx, sandbox.NewSpec(sandbox.WithSpecKit(k.Ref)))
		if resolveErr != nil {
			return nil, resolveErr
		}
		commands, err = box.KitCommandsFrom(composition.Commands), nil
	}
	if err != nil {
		return nil, err
	}
	process, err := commands.InteractiveSession.New().Start(ctx, pty)
	if errors.Is(err, sandbox.ErrNotDeclared) {
		process, err = commands.Interactive().Start(ctx, pty)
	}
	if errors.Is(err, sandbox.ErrNotDeclared) {
		process, err = commands.Entrypoint().Start(ctx, pty)
	}
	return process, err
}

// The local runtime writes this launcher from the installed kit. Like sbx, use
// Bash for a sandbox with no launcher, such as the Shell kit.
const localKitLauncher = `script=$1
parent=${script%/*}
while [ -n "$parent" ]; do
  if [ -e "$parent" ] || [ -L "$parent" ]; then
    if [ ! -d "$parent" ] || [ ! -x "$parent" ]; then
      printf '%s\n' 'error: cannot access the saved agent launcher' >&2
      exit 126
    fi
  fi
  parent=${parent%/*}
done
if [ -e "$script" ] || [ -L "$script" ]; then
  if [ ! -f "$script" ] || [ ! -r "$script" ]; then
    printf '%s\n' 'error: cannot read the saved agent launcher' >&2
    exit 126
  fi
  if [ -x /bin/bash ]; then exec /bin/bash "$script"; fi
  exec /bin/sh "$script"
fi
exec /bin/bash
`

func readSize(ctx context.Context, ws *websocket.Conn) (sandbox.ProcessTerminalSize, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	kind, data, err := ws.Read(ctx)
	if err == nil && kind == websocket.MessageText {
		if size, ok := terminalSize(data); ok {
			return size, nil
		}
	}
	return sandbox.ProcessTerminalSize{}, errors.New("The browser did not send a valid terminal size.")
}

func terminalSize(data []byte) (sandbox.ProcessTerminalSize, bool) {
	var event terminalEvent
	if err := json.Unmarshal(data, &event); err != nil || event.Type != "resize" ||
		event.Rows < 1 || event.Rows > 500 || event.Cols < 1 || event.Cols > 500 {
		return sandbox.ProcessTerminalSize{}, false
	}
	return sandbox.ProcessTerminalSize{Rows: event.Rows, Cols: event.Cols}, true
}

func terminalInput(ctx context.Context, cancel context.CancelFunc, ws *websocket.Conn, attachment *sandbox.Attachment) {
	defer cancel()
	for {
		kind, data, err := ws.Read(ctx)
		if err != nil {
			return
		}
		if kind == websocket.MessageBinary {
			_, _ = attachment.Stdin().Write(data)
		} else if size, ok := terminalSize(data); ok {
			_ = attachment.Resize(size)
		}
	}
}

func sendEvent(ctx context.Context, ws *websocket.Conn, event terminalEvent) error {
	data, err := json.Marshal(event)
	if err != nil {
		return err
	}
	return socketWrite(ctx, ws, websocket.MessageText, data)
}

func socketWrite(ctx context.Context, ws *websocket.Conn, kind websocket.MessageType, data []byte) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return ws.Write(ctx, kind, data)
}
