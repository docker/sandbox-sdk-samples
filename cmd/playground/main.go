// playground is a code-execution service in the spirit of the Go
// playground: POST a snippet, get its output. Every run gets a fresh microVM
// from a warm pool, so a run takes about a second, and the sandbox is
// deleted afterwards, so nothing one user runs can touch another's.
//
//	playground -addr :8080 -warm 3
//	open http://localhost:8080
//	curl -s localhost:8080/api/run -d '{"language":"python","code":"print(6*7)"}'
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"time"

	sandbox "github.com/docker/sandbox-sdk/go"

	"github.com/docker/sandbox-sdk-samples/internal/cli"
	"github.com/docker/sandbox-sdk-samples/internal/pool"
	"github.com/docker/sandbox-sdk-samples/internal/sbx"
)

func main() {
	var (
		addr     = flag.String("addr", "localhost:8080", "listen address")
		warm     = flag.Int("warm", 2, "sandboxes kept ready")
		inFlight = flag.Int("max-runs", 8, "runs at once; more get 429")
		timeout  = flag.Duration("timeout", 15*time.Second, "wall-clock limit per run")
	)
	flag.Parse()

	cli.Main(func(ctx context.Context) error {
		client, err := sbx.NewClient()
		if err != nil {
			return err
		}
		p := pool.New(*warm, newSandbox(client,
			sbx.AppLabels("playground"),
			// A pooled sandbox lives at most this long, even if we crash.
			sandbox.WithSpecTimeout(30*time.Minute),
			sandbox.WithSpecOnTimeout(sandbox.OnTimeoutDelete),
		))
		defer p.Close()

		srv := &server{runner: &Runner{pool: p, timeout: *timeout}, slots: make(chan struct{}, *inFlight)}
		httpSrv := &http.Server{Addr: *addr, Handler: srv.routes(), ReadHeaderTimeout: 10 * time.Second}
		go func() {
			<-ctx.Done()
			shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_ = httpSrv.Shutdown(shutdown)
		}()

		slog.Info("playground listening", "url", "http://"+*addr, "warm", *warm)
		if err := httpSrv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		slog.Info("shutting down, deleting warm sandboxes")
		return nil
	})
}
