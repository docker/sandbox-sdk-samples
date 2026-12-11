package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	sandbox "github.com/docker/sandbox-sdk/go"

	"github.com/docker/sandbox-sdk-samples/internal/pool"
	"github.com/docker/sandbox-sdk-samples/internal/remote"
)

// language says how to run a snippet: where to put it and what to run.
type language struct {
	file string
	argv []string
}

var languages = map[string]language{
	"python": {file: "main.py", argv: []string{"python3", "main.py"}},
	"bash":   {file: "main.sh", argv: []string{"bash", "main.sh"}},
	"sh":     {file: "main.sh", argv: []string{"sh", "main.sh"}},
}

const (
	runDir      = "/home/agent/workspace"
	maxOutput   = 256 << 10
	maxCodeSize = 96 << 10 // travels in an environment variable: Linux caps one at 128 KiB
)

// snippetScript writes $SNIPPET to the file in $1 and runs the rest: one
// process per run instead of an upload then a run. The variable is unset
// before the snippet starts.
const snippetScript = `printf '%s' "$SNIPPET" > "$1" && unset SNIPPET && shift && exec "$@"`

type RunRequest struct {
	Language string `json:"language"`
	Code     string `json:"code"`
	Stdin    string `json:"stdin,omitempty"`
}

type RunResult struct {
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr"`
	ExitCode   int    `json:"exit_code"`
	TimedOut   bool   `json:"timed_out,omitempty"`
	Truncated  bool   `json:"truncated,omitempty"`
	Sandbox    string `json:"sandbox"`
	DurationMS int64  `json:"duration_ms"`
}

// Runner runs untrusted snippets, each in a sandbox of its own taken from
// the pool and deleted afterwards.
type Runner struct {
	pool    *pool.Pool
	timeout time.Duration
}

var errBadRequest = errors.New("bad request")

func (r *Runner) Run(ctx context.Context, req RunRequest) (RunResult, error) {
	lang, ok := languages[req.Language]
	if !ok {
		return RunResult{}, fmt.Errorf("%w: unknown language %q", errBadRequest, req.Language)
	}
	if len(req.Code) > maxCodeSize {
		return RunResult{}, fmt.Errorf("%w: code larger than %d bytes", errBadRequest, maxCodeSize)
	}

	box, err := r.pool.Acquire(ctx)
	if err != nil {
		return RunResult{}, err
	}
	defer r.pool.Discard(box)

	cmd := remote.Command{
		Argv: append([]string{"sh", "-c", snippetScript, "sh", lang.file}, lang.argv...),
		Env:  map[string]string{"SNIPPET": req.Code},
		Dir:  runDir,
	}
	res, err := remote.RunLimited(ctx, box, cmd, strings.NewReader(req.Stdin), remote.Limits{Timeout: r.timeout, MaxOutput: maxOutput})
	if err != nil {
		return RunResult{}, err
	}
	return RunResult{
		Stdout:     string(res.Stdout),
		Stderr:     string(res.Stderr),
		ExitCode:   res.ExitCode,
		TimedOut:   res.TimedOut,
		Truncated:  res.Truncated,
		Sandbox:    box.ID(),
		DurationMS: res.Duration.Milliseconds(),
	}, nil
}

// newSandbox is the pool's factory.
func newSandbox(client *sandbox.Client, opts ...sandbox.CreateOption) pool.Factory {
	return func(ctx context.Context) (*sandbox.Sandbox, error) {
		return client.Sandboxes.Create(ctx, opts...)
	}
}
