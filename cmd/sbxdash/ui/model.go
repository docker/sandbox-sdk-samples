// Package ui is sbxdash's Bubble Tea application. The model owns the
// screen state, backend.go owns every SDK call, and each screen (sandbox
// list, processes, output viewer, prompts) lives in a file of its own.
package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/table"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	sandbox "github.com/docker/sandbox-sdk/go"

	"github.com/docker/sandbox-sdk-samples/internal/cli"
)

type mode int

const (
	modeList mode = iota
	modeProcs
	modeOutput
	modePrompt
	modeConfirm
	modeHelp
)

const (
	listEvery  = 5 * time.Second
	procsEvery = 3 * time.Second
)

type Model struct {
	be     backend
	target string
	width  int
	height int
	mode   mode
	back   mode // where esc returns to from an overlay

	// sandbox list
	boxes    []*sandbox.Sandbox
	filter   string
	table    table.Model
	details  map[string]*sandbox.Sandbox
	listing  bool
	lastList time.Time
	busy     map[string]string // sandbox id -> action in flight

	// processes of one sandbox
	procBox   *sandbox.Sandbox
	procs     []*sandbox.Process
	procTable table.Model
	lastProcs time.Time

	// output viewer, for an exec result or a followed process
	view    viewport.Model
	outName string
	out     *strings.Builder // a pointer: Model is copied on every update, a Builder must not be
	follow  *sandbox.Process
	pos     uint64
	reading bool

	prompt  *prompt
	confirm *confirm

	spin      spinner.Model
	status    string
	statusErr bool
}

// New builds the application for a client; ctx bounds every call it makes.
func New(ctx context.Context, client *sandbox.Client, target string) Model {
	t := table.New(table.WithFocused(true), table.WithStyles(tableStyles()))
	pt := table.New(table.WithFocused(true), table.WithStyles(tableStyles()))
	return Model{
		be:        backend{client: client, ctx: ctx},
		target:    target,
		table:     t,
		procTable: pt,
		details:   map[string]*sandbox.Sandbox{},
		busy:      map[string]string{},
		spin:      spinner.New(spinner.WithSpinner(spinner.MiniDot), spinner.WithStyle(lipgloss.NewStyle().Foreground(accent))),
		view:      viewport.New(80, 20),
		out:       &strings.Builder{},
		listing:   true,
	}
}

func (m Model) Init() tea.Cmd {
	return tea.Batch(m.be.list(), tick(time.Second), m.spin.Tick)
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.layout()
		return m, nil

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd

	case tickMsg:
		// poll mutates m: call it before m is copied into the return values.
		cmd := m.poll()
		return m, tea.Batch(tick(time.Second), cmd)

	case sandboxesMsg:
		m.listing, m.lastList = false, time.Now()
		if msg.err != nil {
			return m.fail(msg.err), nil
		}
		m.boxes = msg.boxes
		m.refreshRows()
		return m, m.wantDetail()

	case detailMsg:
		if msg.err == nil {
			m.details[msg.box.ID()] = msg.box
		}
		return m, nil

	case opDoneMsg:
		delete(m.busy, msg.id)
		if msg.err != nil {
			return m.fail(fmt.Errorf("%s: %w", msg.what, msg.err)), nil
		}
		m = m.say(msg.what + " done")
		delete(m.details, msg.id)
		cmds := []tea.Cmd{m.relist()}
		if m.mode == modeProcs && m.procBox != nil {
			cmds = append(cmds, m.be.processes(m.procBox))
		}
		return m, tea.Batch(cmds...)

	case execMsg:
		return m.showExec(msg), nil

	case processesMsg:
		m.lastProcs = time.Now()
		if msg.err != nil {
			return m.fail(msg.err), nil
		}
		if m.procBox != nil && msg.sandboxID == m.procBox.ID() {
			m.procs = msg.procs
			m.refreshProcRows()
		}
		return m, nil

	case outputMsg:
		return m.appendOutput(msg), nil

	case shellDoneMsg:
		cmd := m.relist()
		if msg.err != nil {
			return m.fail(fmt.Errorf("shell: %w", msg.err)), cmd
		}
		return m.say("shell closed"), cmd

	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		switch m.mode {
		case modePrompt:
			return m.updatePrompt(msg)
		case modeConfirm:
			return m.updateConfirm(msg)
		case modeOutput:
			return m.updateOutput(msg)
		case modeProcs:
			return m.updateProcs(msg)
		case modeHelp:
			m.mode = modeList
			return m, nil
		default:
			return m.updateList(msg)
		}
	}
	return m, nil
}

// poll issues the periodic reads the current screen needs.
func (m *Model) poll() tea.Cmd {
	var cmds []tea.Cmd
	if !m.listing && time.Since(m.lastList) > listEvery {
		cmds = append(cmds, m.relist())
	}
	if m.mode == modeProcs && m.procBox != nil && time.Since(m.lastProcs) > procsEvery {
		m.lastProcs = time.Now()
		cmds = append(cmds, m.be.processes(m.procBox))
	}
	if m.follow != nil && !m.reading {
		m.reading = true
		cmds = append(cmds, m.be.output(m.follow, m.pos))
	}
	return tea.Batch(cmds...)
}

func (m *Model) relist() tea.Cmd {
	m.listing = true
	return m.be.list()
}

func (m Model) say(s string) Model {
	m.status, m.statusErr = s, false
	return m
}

func (m Model) fail(err error) Model {
	m.status, m.statusErr = cli.Describe(err), true
	return m
}

func (m *Model) layout() {
	bodyH := max(m.height-4, 5)
	listH := max(bodyH/2, 5)
	m.table.SetHeight(listH)
	m.table.SetColumns(sandboxColumns(m.width))
	m.procTable.SetHeight(bodyH - 2)
	m.procTable.SetColumns(processColumns(m.width))
	m.view.Width, m.view.Height = m.width-4, bodyH-3
}

func (m Model) View() string {
	if m.width == 0 {
		return "loading…"
	}
	var body string
	switch m.mode {
	case modeProcs:
		body = m.viewProcs()
	case modeOutput:
		body = m.viewOutput()
	case modeHelp:
		body = m.viewHelp()
	default:
		body = m.viewList()
	}
	switch m.mode {
	case modePrompt:
		body = m.overlay(m.viewPrompt())
	case modeConfirm:
		body = m.overlay(m.viewConfirm())
	}
	return lipgloss.JoinVertical(lipgloss.Left, m.viewHeader(), body, m.viewFooter())
}

func (m Model) viewHeader() string {
	running := 0
	for _, b := range m.boxes {
		if b.Status() == sandbox.SandboxStatusRunning {
			running++
		}
	}
	activity := ""
	if m.listing || len(m.busy) > 0 || m.reading {
		activity = m.spin.View() + " "
	}
	right := dimStyle.Render(fmt.Sprintf("%s%d sandboxes · %d running · %s", activity, len(m.boxes), running, m.target))
	left := titleStyle.Render("🐳 sbxdash")
	gap := max(m.width-lipgloss.Width(left)-lipgloss.Width(right), 1)
	return left + strings.Repeat(" ", gap) + right + "\n"
}

func (m Model) viewFooter() string {
	status := dimStyle.Render(m.status)
	if m.statusErr {
		status = errorStyle.Render("✗ " + m.status)
	}
	return lipgloss.NewStyle().MaxWidth(m.width).Render(status) + "\n" + m.hints()
}

func (m Model) hints() string {
	var pairs [][2]string
	switch m.mode {
	case modeProcs:
		pairs = [][2]string{{"enter", "output"}, {"K", "terminate"}, {"9", "kill"}, {"r", "refresh"}, {"esc", "back"}}
	case modeOutput:
		pairs = [][2]string{{"↑↓/pgup/pgdn", "scroll"}, {"G", "bottom"}, {"esc", "back"}}
	case modePrompt:
		pairs = [][2]string{{"enter", "submit"}, {"tab", "next field"}, {"esc", "cancel"}}
	case modeConfirm:
		pairs = [][2]string{{"y", "yes"}, {"n/esc", "no"}}
	default:
		pairs = [][2]string{{"n", "new"}, {"enter", "shell"}, {"x", "exec"}, {"p", "processes"}, {"S", "start/stop"}, {"d", "delete"}, {"/", "filter"}, {"?", "more"}, {"q", "quit"}}
	}
	parts := make([]string, 0, len(pairs))
	for _, p := range pairs {
		parts = append(parts, keyStyle.Render(p[0])+" "+dimStyle.Render(p[1]))
	}
	return lipgloss.NewStyle().MaxWidth(m.width).Render(strings.Join(parts, "  "))
}

func (m Model) overlay(box string) string {
	return lipgloss.Place(m.width, m.height-4, lipgloss.Center, lipgloss.Center, box)
}
