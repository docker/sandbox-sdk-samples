package ui

import (
	"context"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	sandbox "github.com/docker/sandbox-sdk/go"

	"github.com/docker/sandbox-sdk-samples/internal/remote"
	"github.com/docker/sandbox-sdk-samples/internal/sbx"
)

// backend turns SDK calls into tea.Cmds: each runs off the UI goroutine
// and reports back with a message. The UI never calls the SDK directly.
type backend struct {
	client *sandbox.Client
	ctx    context.Context
}

const callTimeout = 2 * time.Minute

func (b backend) call() (context.Context, context.CancelFunc) {
	return context.WithTimeout(b.ctx, callTimeout)
}

// Messages.

type sandboxesMsg struct {
	boxes []*sandbox.Sandbox
	err   error
}

type detailMsg struct {
	box *sandbox.Sandbox
	err error
}

// opDoneMsg reports the end of an action on a sandbox.
type opDoneMsg struct {
	what string
	id   string
	err  error
}

type execMsg struct {
	title string
	res   remote.CapturedOutput
	err   error
}

type processesMsg struct {
	sandboxID string
	procs     []*sandbox.Process
	err       error
}

type outputMsg struct {
	procID string
	out    sandbox.ProcessOutput
	err    error
}

type shellDoneMsg struct{ err error }

type tickMsg time.Time

func tick(d time.Duration) tea.Cmd {
	return tea.Tick(d, func(t time.Time) tea.Msg { return tickMsg(t) })
}

// Commands.

func (b backend) list() tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := b.call()
		defer cancel()
		var boxes []*sandbox.Sandbox
		for box, err := range b.client.Sandboxes.List(ctx, sandbox.ListSandboxesOptions{OrderBy: sandbox.SandboxOrderCreatedAtDesc}) {
			if err != nil {
				return sandboxesMsg{err: err}
			}
			boxes = append(boxes, box)
		}
		return sandboxesMsg{boxes: boxes}
	}
}

// detail reads one sandbox in full: list handles carry no labels or
// environment.
func (b backend) detail(id string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := b.call()
		defer cancel()
		box, err := b.client.Sandboxes.Get(ctx, id)
		return detailMsg{box: box, err: err}
	}
}

func (b backend) create(name, kit string, timeout time.Duration) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := b.call()
		defer cancel()
		opts := []sandbox.CreateOption{sbx.AppLabels("sbxdash"), sandbox.WithCreateDisplayName(name)}
		if kit != "" {
			opts = append(opts, sandbox.WithSpecKit(kit))
		}
		if timeout > 0 {
			opts = append(opts, sandbox.WithSpecTimeout(timeout))
		}
		box, err := b.client.Sandboxes.Create(ctx, opts...)
		id := ""
		if box != nil {
			id = box.ID()
		}
		return opDoneMsg{what: "create " + name, id: id, err: err}
	}
}

func (b backend) action(what string, box *sandbox.Sandbox, fn func(context.Context, *sandbox.Sandbox) error) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := b.call()
		defer cancel()
		return opDoneMsg{what: what, id: box.ID(), err: fn(ctx, box)}
	}
}

func (b backend) start(box *sandbox.Sandbox) tea.Cmd {
	return b.action("start", box, func(ctx context.Context, s *sandbox.Sandbox) error { return s.Start(ctx) })
}

func (b backend) stop(box *sandbox.Sandbox) tea.Cmd {
	return b.action("stop", box, func(ctx context.Context, s *sandbox.Sandbox) error { return s.Stop(ctx) })
}

func (b backend) delete(box *sandbox.Sandbox) tea.Cmd {
	return b.action("delete", box, func(ctx context.Context, s *sandbox.Sandbox) error { return s.Delete(ctx) })
}

func (b backend) renew(box *sandbox.Sandbox, d time.Duration) tea.Cmd {
	return b.action("renew timeout", box, func(ctx context.Context, s *sandbox.Sandbox) error { return s.RenewTimeout(ctx, d) })
}

func (b backend) rename(box *sandbox.Sandbox, name string) tea.Cmd {
	return b.action("rename", box, func(ctx context.Context, s *sandbox.Sandbox) error {
		return s.Update(ctx, sandbox.SandboxPatch{DisplayName: name})
	})
}

func (b backend) exec(box *sandbox.Sandbox, command string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := b.call()
		defer cancel()
		res, err := remote.CaptureOutput(ctx, box.Command("bash", "-lc", command), remote.MaxCapturedOutput)
		return execMsg{title: command, res: res, err: err}
	}
}

// startBackground starts a command that outlives the dashboard, tagged so
// the processes view can tell it from shells.
func (b backend) startBackground(box *sandbox.Sandbox, command string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := b.call()
		defer cancel()
		_, err := box.Command("bash", "-lc", command).Start(ctx, sandbox.WithProcessTag("sbxdash"), sandbox.WithProcessLabel(command))
		return opDoneMsg{what: "start " + command, id: box.ID(), err: err}
	}
}

func (b backend) processes(box *sandbox.Sandbox) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := b.call()
		defer cancel()
		var procs []*sandbox.Process
		for p, err := range box.Processes(ctx, sandbox.ListProcessesOptions{OrderBy: sandbox.ProcessOrderCreatedAtDesc}) {
			if err != nil {
				return processesMsg{sandboxID: box.ID(), err: err}
			}
			procs = append(procs, p)
		}
		return processesMsg{sandboxID: box.ID(), procs: procs}
	}
}

// output reads what a process wrote after position from.
func (b backend) output(p *sandbox.Process, from uint64) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := b.call()
		defer cancel()
		out, err := p.ReadOutput(ctx, from)
		return outputMsg{procID: p.ID(), out: out, err: err}
	}
}

func (b backend) signal(p *sandbox.Process, sig sandbox.Signal) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := b.call()
		defer cancel()
		return opDoneMsg{what: "signal " + string(sig), id: p.ID(), err: p.Signal(ctx, sig)}
	}
}
