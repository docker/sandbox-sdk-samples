package main

import (
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
)

//go:embed static
var static embed.FS

type server struct {
	runner *Runner
	slots  chan struct{} // bounds the runs in flight
}

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	sub, _ := fs.Sub(static, "static")
	mux.Handle("GET /", http.FileServerFS(sub))
	mux.HandleFunc("POST /api/run", s.handleRun)
	mux.HandleFunc("GET /api/status", s.handleStatus)
	return mux
}

func (s *server) handleRun(w http.ResponseWriter, r *http.Request) {
	var req RunRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2*maxCodeSize)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		writeError(w, http.StatusTooManyRequests, errors.New("too many runs in flight, try again"))
		return
	}

	res, err := s.runner.Run(r.Context(), req)
	switch {
	case errors.Is(err, errBadRequest):
		writeError(w, http.StatusBadRequest, err)
	case err != nil:
		slog.Error("run", "err", err)
		writeError(w, http.StatusBadGateway, err)
	default:
		slog.Info("run", "language", req.Language, "exit", res.ExitCode, "ms", res.DurationMS, "sandbox", res.Sandbox)
		writeJSON(w, http.StatusOK, res)
	}
}

func (s *server) handleStatus(w http.ResponseWriter, _ *http.Request) {
	langs := make([]string, 0, len(languages))
	for name := range languages {
		langs = append(langs, name)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"warm_sandboxes": s.runner.pool.Ready(),
		"runs_in_flight": len(s.slots),
		"languages":      langs,
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
