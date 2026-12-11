package ui

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/table"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	sandbox "github.com/docker/sandbox-sdk/go"
)

func sandboxColumns(width int) []table.Column {
	fixed := 34 + 14 + 14 + 10 // id, status, kits, age
	name := max(width-fixed-10, 12)
	return []table.Column{
		{Title: "NAME", Width: name},
		{Title: "STATUS", Width: 14},
		{Title: "ID", Width: 34},
		{Title: "KITS", Width: 14},
		{Title: "AGE", Width: 10},
	}
}

// visible is the list after the filter.
func (m Model) visible() []*sandbox.Sandbox {
	if m.filter == "" {
		return m.boxes
	}
	var out []*sandbox.Sandbox
	for _, b := range m.boxes {
		if strings.Contains(strings.ToLower(b.DisplayName()), strings.ToLower(m.filter)) || strings.Contains(b.ID(), m.filter) {
			out = append(out, b)
		}
	}
	return out
}

func (m Model) selected() *sandbox.Sandbox {
	v := m.visible()
	if i := m.table.Cursor(); i >= 0 && i < len(v) {
		return v[i]
	}
	return nil
}

// refreshRows rebuilds the table, keeping the cursor on the same sandbox.
func (m *Model) refreshRows() {
	var keep string
	if s := m.selected(); s != nil {
		keep = s.ID()
	}
	v := m.visible()
	rows := make([]table.Row, 0, len(v))
	cursor := 0
	for i, b := range v {
		if b.ID() == keep {
			cursor = i
		}
		status := statusIcon(b.Status()) + " " + string(b.Status())
		if action, ok := m.busy[b.ID()]; ok {
			status = "◌ " + action
		}
		rows = append(rows, table.Row{b.DisplayName(), status, b.ID(), kits(b.Info().Kits), age(b.Info().CreatedAt)})
	}
	setRows(&m.table, rows, cursor)
}

// setRows replaces a table's rows and puts the cursor on a valid row. The
// table clamps a cursor set on an empty table to -1 and keeps it there when
// rows arrive, which would leave nothing selected.
func setRows(t *table.Model, rows []table.Row, cursor int) {
	t.SetRows(rows)
	if len(rows) > 0 {
		t.SetCursor(min(max(cursor, 0), len(rows)-1))
	}
}

// wantDetail reads the selected sandbox in full when we have not yet.
func (m Model) wantDetail() tea.Cmd {
	s := m.selected()
	if s == nil {
		return nil
	}
	if _, ok := m.details[s.ID()]; ok {
		return nil
	}
	return m.be.detail(s.ID())
}

func (m Model) updateList(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	box := m.selected()
	switch msg.String() {
	case "q", "esc":
		if msg.String() == "esc" && m.filter != "" {
			m.filter = ""
			m.refreshRows()
			return m, nil
		}
		return m, tea.Quit
	case "?":
		m.mode = modeHelp
		return m, nil
	case "r":
		delete(m.details, idOf(box))
		cmd := tea.Batch(m.relist(), m.wantDetail())
		return m.say("refreshing…"), cmd
	case "n":
		return m.openPrompt(createPrompt()), nil
	case "/":
		return m.openPrompt(filterPrompt(m.filter)), nil
	}

	if box == nil {
		var cmd tea.Cmd
		m.table, cmd = m.table.Update(msg)
		return m, cmd
	}
	running := box.Status() == sandbox.SandboxStatusRunning
	switch msg.String() {
	case "enter", "s":
		if !running {
			return m.fail(fmt.Errorf("%s is %s: start it with S", box.DisplayName(), box.Status())), nil
		}
		return m, m.be.shell(box)
	case "x":
		if !running {
			return m.fail(fmt.Errorf("%s is not running", box.DisplayName())), nil
		}
		return m.openPrompt(execPrompt(box)), nil
	case "b":
		return m.openPrompt(backgroundPrompt(box)), nil
	case "p":
		m.mode, m.procBox, m.procs = modeProcs, box, nil
		m.refreshProcRows()
		m.lastProcs = time.Now()
		return m, m.be.processes(box)
	case "S":
		if running {
			return m.busyWith(box, "stopping", m.be.stop(box))
		}
		return m.busyWith(box, "starting", m.be.start(box))
	case "d":
		return m.openConfirm(fmt.Sprintf("Delete %s and everything in it?", box), "deleting", box, m.be.delete(box)), nil
	case "R":
		return m.openPrompt(renamePrompt(box)), nil
	case "t":
		return m.openPrompt(renewPrompt(box)), nil
	}

	var cmd tea.Cmd
	m.table, cmd = m.table.Update(msg)
	return m, tea.Batch(cmd, m.wantDetail())
}

func (m Model) busyWith(box *sandbox.Sandbox, action string, cmd tea.Cmd) (tea.Model, tea.Cmd) {
	m.busy[box.ID()] = action
	m.refreshRows()
	return m.say(action + " " + box.DisplayName() + "…"), cmd
}

func (m Model) viewList() string {
	if len(m.boxes) == 0 && !m.listing {
		empty := dimStyle.Render("No sandboxes yet. Press ") + keyStyle.Render("n") + dimStyle.Render(" to create one.")
		return lipgloss.Place(m.width, m.height-4, lipgloss.Center, lipgloss.Center, empty)
	}
	list := m.table.View()
	if m.filter != "" {
		list = dimStyle.Render("filter: ") + m.filter + "\n" + list
	}
	return list + "\n" + m.viewDetail()
}

func (m Model) viewDetail() string {
	s := m.selected()
	if s == nil {
		return ""
	}
	info := s.Info()
	full, complete := m.details[s.ID()]
	if complete {
		info = full.Info()
	}
	row := func(label, value string) string {
		return labelStyle.Render(label) + value
	}
	lines := []string{
		headerStyle.Render(info.DisplayName) + "  " + statusStyle(info.Status).Render(statusIcon(info.Status)+" "+string(info.Status)),
		row("id", info.ID),
		row("created", info.CreatedAt.Local().Format(time.DateTime)+dimStyle.Render(" ("+age(info.CreatedAt)+" ago)")),
		row("image", info.ImageRef),
		row("on timeout", string(info.OnTimeout)),
	}
	for _, k := range info.Kits {
		lines = append(lines, row("kit", fmt.Sprintf("%s %s %s", k.Name, dimStyle.Render(string(k.Kind)), dimStyle.Render(k.Ref))))
	}
	if complete {
		lines = append(lines, row("labels", kv(info.Labels)), row("env", kv(info.Environment)))
		for _, c := range info.Bindings.Credentials {
			lines = append(lines, row("credential", fmt.Sprintf("%s → %s (%s)", c.Service, c.SecretID, c.Outcome)))
		}
		for _, v := range info.Bindings.Volumes {
			lines = append(lines, row("volume", fmt.Sprintf("%s → %s (%s)", v.Path, v.VolumeID, v.Outcome)))
		}
		if info.Failure != nil {
			lines = append(lines, row("failure", errorStyle.Render(info.Failure.Reason+": "+info.Failure.Message)))
		}
	} else {
		lines = append(lines, dimStyle.Render(m.spin.View()+" reading details…"))
	}
	return panelStyle.Width(m.width - 2).MaxHeight(m.height - m.table.Height() - 6).Render(strings.Join(lines, "\n"))
}

func (m Model) viewHelp() string {
	keys := [][2]string{
		{"n", "create a sandbox (name, kit, timeout)"},
		{"enter / s", "open a shell in the selected sandbox"},
		{"x", "run a command and show its output"},
		{"b", "start a command in the background (see it under p)"},
		{"p", "processes of the sandbox: follow output, terminate, kill"},
		{"S", "start or stop"},
		{"t", "renew the timeout"},
		{"R", "rename"},
		{"d", "delete"},
		{"/", "filter by name or id (esc clears)"},
		{"r", "refresh now"},
		{"q", "quit"},
	}
	var b strings.Builder
	b.WriteString(headerStyle.Render("Keys") + "\n\n")
	for _, k := range keys {
		b.WriteString(keyStyle.Width(12).Render(k[0]) + k[1] + "\n")
	}
	b.WriteString("\n" + dimStyle.Render("Sandboxes created here are labelled sdk-examples/app=sbxdash. Any key closes this."))
	return lipgloss.Place(m.width, m.height-4, lipgloss.Center, lipgloss.Center, modalStyle.Render(b.String()))
}

func kits(ks []sandbox.SandboxKit) string {
	names := make([]string, 0, len(ks))
	for _, k := range ks {
		names = append(names, k.Name)
	}
	return strings.Join(names, ",")
}

func kv(m map[string]string) string {
	if len(m) == 0 {
		return dimStyle.Render("none")
	}
	parts := make([]string, 0, len(m))
	for _, k := range slices.Sorted(maps.Keys(m)) {
		parts = append(parts, k+"="+m[k])
	}
	return strings.Join(parts, "  ")
}

func age(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

func idOf(b *sandbox.Sandbox) string {
	if b == nil {
		return ""
	}
	return b.ID()
}
