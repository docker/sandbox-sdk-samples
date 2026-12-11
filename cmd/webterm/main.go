// webterm puts a sandbox shell in your browser: xterm.js on one side, a
// pseudo-terminal in a microVM on the other, bridged over a WebSocket. Each
// tab gets its own fresh sandbox, deleted when the tab closes; or point
// every tab at one sandbox with -sandbox.
//
//	webterm                                 # http://localhost:8081
//	webterm -sandbox sbx_... -shell 'tmux new -A -s main'
//
// It serves on localhost by default: whoever can open the page can run
// commands on your account.
package main

import (
	"context"
	"embed"
	"errors"
	"flag"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	sandbox "github.com/docker/sandbox-sdk/go"

	"github.com/docker/sandbox-sdk-samples/internal/cli"
	"github.com/docker/sandbox-sdk-samples/internal/sbx"
)

//go:embed static
var static embed.FS

type config struct {
	sandboxID string
	kit       string
	shell     []string
}

func main() {
	var (
		addr  = flag.String("addr", "localhost:8081", "listen address")
		cfg   config
		shell string
	)
	flag.StringVar(&cfg.sandboxID, "sandbox", "", "attach every tab to this existing sandbox instead of a fresh one each")
	flag.StringVar(&cfg.kit, "kit", "", "workload kit for fresh sandboxes")
	flag.StringVar(&shell, "shell", "bash -l", "command to run in the terminal")
	flag.Parse()
	cfg.shell = strings.Fields(shell)

	cli.Main(func(ctx context.Context) error {
		client, err := sbx.NewClient()
		if err != nil {
			return err
		}
		return serve(ctx, *addr, client, cfg)
	})
}

func serve(ctx context.Context, addr string, client *sandbox.Client, cfg config) error {
	sub, _ := fs.Sub(static, "static")
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(sub))
	var sessions sync.WaitGroup
	mux.HandleFunc("GET /ws", func(w http.ResponseWriter, r *http.Request) {
		sessions.Add(1)
		defer sessions.Done()
		// Accept refuses cross-origin requests by default: another site
		// open in the browser cannot drive a terminal.
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = ws.CloseNow() }()
		ws.SetReadLimit(1 << 20)
		// The session ends with the request or with the server.
		sctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		stop := context.AfterFunc(ctx, cancel)
		defer stop()

		s := &session{ws: ws, client: client, cfg: cfg}
		if err := s.run(sctx); err != nil && !isClosed(err) {
			slog.Warn("session", "err", err)
		}
		_ = ws.Close(websocket.StatusNormalClosure, "")
	})

	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		// Hijacked WebSockets are not tracked by Shutdown; their sessions end
		// with ctx above and clean up their sandboxes before we exit.
		shutdown, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	slog.Info("webterm listening", "url", "http://"+addr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	slog.Info("waiting for sessions to delete their sandboxes")
	sessions.Wait()
	return nil
}

func isClosed(err error) bool {
	return errors.Is(err, context.Canceled) || websocket.CloseStatus(err) != -1
}
