// Package parley runs a conversation between two AI agents, each in a
// sandbox of its own, running the agent CLI its kit declares. The package
// holds the whole conversation (who speaks, what each agent is told, when
// it ends) and reports it as events; it knows nothing about the UI showing
// them.
package parley

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	sandbox "github.com/docker/sandbox-sdk/go"

	"github.com/docker/sandbox-sdk-samples/internal/remote"
	"github.com/docker/sandbox-sdk-samples/internal/sbx"
)

// Workspace is where the agents work, and what a shared workspace mirrors.
const Workspace = "/home/agent/workspace"

// Profile is an agent and the kit that runs it.
type Profile struct {
	Name string `json:"name"`
	Kit  string `json:"kit"`
}

var (
	Claude = Profile{Name: "Claude", Kit: "oci://docker.io/sbx/claude:latest"}
	Codex  = Profile{Name: "Codex", Kit: "oci://docker.io/sbx/codex:latest"}
)

// Agent is one agent in its sandbox. Its CLI's prompt command (the kit's
// Session.Prompt) gives one answer per call, without memory of the last:
// the conversation so far travels in each prompt.
type Agent struct {
	profile  Profile
	Box      *sandbox.Sandbox
	commands *sandbox.KitCommands
}

var _ Speaker = (*Agent)(nil)

func (a *Agent) Name() string { return a.profile.Name }
func (a *Agent) Kit() string  { return a.profile.Kit }

// Provision creates the agent's sandbox. The account's default secret for
// the kit's service (Anthropic, OpenAI) is bound to it automatically.
func Provision(ctx context.Context, client *sandbox.Client, p Profile, timeout time.Duration) (*Agent, error) {
	box, err := client.Sandboxes.Create(ctx,
		sandbox.WithCreateDisplayName("parley-"+strings.ToLower(p.Name)),
		sbx.AppLabels("parley"), sandbox.WithSpecKit(p.Kit), sandbox.WithSpecTimeout(timeout))
	if err != nil {
		return nil, err
	}
	commands, err := box.KitCommands(ctx)
	if err != nil {
		_ = sbx.Delete(ctx, box)
		return nil, fmt.Errorf("%s: kit commands: %w", p.Name, err)
	}
	return &Agent{profile: p, Box: box, commands: commands}, nil
}

// Credential reports how the agent's model credential was bound: "bound"
// when the account had a default secret for it.
func (a *Agent) Credential() string {
	creds := a.Box.Info().Bindings.Credentials
	if len(creds) == 0 {
		return "none"
	}
	return creds[0].Service + " " + string(creds[0].Outcome)
}

// Say sends prompt and returns the agent's answer. What the agent reports
// while it works (Codex narrates the commands it runs) goes to activity, a
// line at a time.
func (a *Agent) Say(ctx context.Context, prompt string, activity func(line string)) (string, error) {
	var stdout bytes.Buffer
	lines := &lineWriter{emit: activity, echo: &echoFilter{}}
	exit, err := remote.RunNoInput(ctx, a.commands.Session.Prompt(prompt), &stdout, lines)
	lines.flush()
	if err != nil {
		return "", err
	}
	if exit.ExitCode != 0 {
		return "", fmt.Errorf("%s exited with code %d: %s", a.Name(), exit.ExitCode, lines.tail())
	}
	answer := strings.TrimSpace(stdout.String())
	if answer == "" {
		return "", errors.New(a.Name() + " gave no answer")
	}
	return answer, nil
}

// ResetWorkspace empties the agent's workspace, for a new conversation.
func (a *Agent) ResetWorkspace(ctx context.Context) error {
	_, err := a.Box.Command("find", Workspace, "-mindepth", "1", "-delete").Output(ctx)
	var exitErr *sandbox.ExitError
	if errors.As(err, &exitErr) {
		return remote.ExitErr("reset workspace", exitErr.ProcessExit, exitErr.Stderr)
	}
	return err
}

// MirrorAgents mirrors one agent's workspace over the other's, for a
// conversation in a shared workspace.
func MirrorAgents(agents [2]*Agent) Mirror {
	return func(ctx context.Context, from, to int) error {
		return remote.MirrorDir(ctx, agents[from].Box, Workspace, agents[to].Box, Workspace)
	}
}

// noise are lines agent CLIs log that say nothing about the conversation.
var noise = []string{
	"codex_models_manager",                // Codex failing to refresh its model list with the sandbox's credential
	"no stdin data received",              // Claude noting that stdin was empty, which is on purpose
	"Reading additional input from stdin", // Codex, about the same
}

// lineWriter splits what an agent writes into lines for the activity feed,
// keeping the last ones for an error message.
type lineWriter struct {
	mu   sync.Mutex
	emit func(string)
	echo *echoFilter
	buf  []byte
	last []string
}

// echoFilter hides what an agent's log repeats of its answer, which the
// conversation shows anyway. Codex's log is sections under one-word headers:
// "exec" (a command it runs), "thinking", and "codex" (what it says, ending
// with the answer), closed by "tokens used" and the count.
type echoFilter struct{ hiding bool }

var sectionHeaders = map[string]bool{"exec": true, "thinking": true, "codex": true, "user": true, "tokens used": true, "apply_patch": true}

func (f *echoFilter) keep(line string) bool {
	head := strings.TrimSpace(line)
	if sectionHeaders[head] {
		f.hiding = head == "codex" || head == "tokens used" || head == "user"
		return !f.hiding
	}
	return !f.hiding
}

func (w *lineWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf = append(w.buf, p...)
	for {
		i := bytes.IndexByte(w.buf, '\n')
		if i < 0 {
			return len(p), nil
		}
		w.line(string(w.buf[:i]))
		w.buf = w.buf[i+1:]
	}
}

func (w *lineWriter) flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.buf) > 0 {
		w.line(string(w.buf))
		w.buf = nil
	}
}

func (w *lineWriter) line(l string) {
	l = strings.TrimRight(l, "\r")
	if strings.TrimSpace(l) == "" {
		return
	}
	for _, n := range noise {
		if strings.Contains(l, n) {
			return
		}
	}
	w.last = append(w.last, l) // errors keep everything
	if w.echo != nil && !w.echo.keep(l) {
		if len(w.last) > 5 {
			w.last = w.last[1:]
		}
		return
	}
	if len(w.last) > 5 {
		w.last = w.last[1:]
	}
	if w.emit != nil {
		w.emit(l)
	}
}

func (w *lineWriter) tail() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return strings.Join(w.last, " | ")
}
