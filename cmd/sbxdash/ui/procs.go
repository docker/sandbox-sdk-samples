package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/table"
	tea "github.com/charmbracelet/bubbletea"
	sandbox "github.com/docker/sandbox-sdk/go"
)

func processColumns(width int) []table.Column {
	fixed := 30 + 8 + 14 + 10 + 10
	return []table.Column{
		{Title: "ID", Width: 30},
		{Title: "PID", Width: 8},
		{Title: "STATUS", Width: 14},
		{Title: "TAG", Width: 10},
		{Title: "AGE", Width: 10},
		{Title: "LABEL", Width: max(width-fixed-12, 10)},
	}
}

func (m *Model) refreshProcRows() {
	rows := make([]table.Row, 0, len(m.procs))
	for _, p := range m.procs {
		info := p.Info()
		status := string(info.Status)
		if info.ExitCode != nil {
			status = fmt.Sprintf("exited (%d)", *info.ExitCode)
		}
		rows = append(rows, table.Row{info.ID, fmt.Sprint(info.PID), status, info.Tag, age(info.CreatedAt), info.Label})
	}
	setRows(&m.procTable, rows, m.procTable.Cursor())
}

func (m Model) selectedProc() *sandbox.Process {
	if i := m.procTable.Cursor(); i >= 0 && i < len(m.procs) {
		return m.procs[i]
	}
	return nil
}

func (m Model) updateProcs(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	p := m.selectedProc()
	switch msg.String() {
	case "esc", "q":
		m.mode, m.procBox, m.procs = modeList, nil, nil
		return m, nil
	case "r":
		return m, m.be.processes(m.procBox)
	case "enter":
		if p != nil {
			return m.followProcess(p)
		}
	case "K", "9":
		if p == nil {
			break
		}
		if p.Status() == sandbox.ProcessStatusExited {
			return m.say(p.ID() + " has already exited"), nil
		}
		if msg.String() == "9" {
			return m.say("killing " + p.ID()), m.be.signal(p, sandbox.SignalKill)
		}
		return m.say("terminating " + p.ID()), m.be.signal(p, sandbox.SignalTerm)
	}
	var cmd tea.Cmd
	m.procTable, cmd = m.procTable.Update(msg)
	return m, cmd
}

func (m Model) viewProcs() string {
	title := headerStyle.Render("Processes in "+m.procBox.DisplayName()) + dimStyle.Render("  "+m.procBox.ID())
	if len(m.procs) == 0 {
		return title + "\n\n" + dimStyle.Render("  no processes yet: open a shell (enter) or start one in the background (b)")
	}
	return title + "\n" + m.procTable.View()
}

// Output viewer.

func (m Model) showExec(msg execMsg) Model {
	if msg.err != nil {
		return m.fail(msg.err)
	}
	m.back, m.mode, m.follow = m.mode, modeOutput, nil
	m.outName = "$ " + msg.title
	m.out.Reset()
	m.out.Write(msg.res.Stdout)
	if len(msg.res.Stderr) > 0 {
		m.out.WriteString(errorStyle.Render(string(msg.res.Stderr)))
	}
	footer := fmt.Sprintf("\n— exit code %d", msg.res.ExitCode)
	if msg.res.Incomplete {
		footer += " (output truncated)"
	}
	m.out.WriteString(dimStyle.Render(footer))
	m.view.SetContent(m.out.String())
	m.view.GotoTop()
	return m.say("")
}

// followProcess shows a process's output so far and keeps polling for
// more, from the last position read, until it exits.
func (m Model) followProcess(p *sandbox.Process) (Model, tea.Cmd) {
	m.back, m.mode = m.mode, modeOutput
	m.outName = p.ID() + " " + p.Info().Label
	m.out.Reset()
	m.view.SetContent("")
	m.follow, m.pos, m.reading = p, 0, true
	return m, m.be.output(p, 0)
}

func (m Model) appendOutput(msg outputMsg) Model {
	m.reading = false
	if m.follow == nil || msg.procID != m.follow.ID() {
		return m // a read for a viewer that has been closed since
	}
	if msg.err != nil {
		m.follow = nil
		return m.fail(msg.err)
	}
	m.out.Write(msg.out.Combined())
	m.pos = msg.out.Position
	if msg.out.Exited != nil {
		m.out.WriteString(dimStyle.Render(fmt.Sprintf("\n— exited with code %d (%s)", msg.out.Exited.ExitCode, msg.out.Exited.Reason)))
		m.follow = nil
	}
	atBottom := m.view.AtBottom()
	m.view.SetContent(m.out.String())
	if atBottom {
		m.view.GotoBottom()
	}
	return m
}

func (m Model) updateOutput(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "q":
		m.mode, m.follow = m.back, nil
		return m, nil
	case "G":
		m.view.GotoBottom()
		return m, nil
	case "g":
		m.view.GotoTop()
		return m, nil
	}
	var cmd tea.Cmd
	m.view, cmd = m.view.Update(msg)
	return m, cmd
}

func (m Model) viewOutput() string {
	live := ""
	if m.follow != nil {
		live = "  " + m.spin.View() + dimStyle.Render(" live")
	}
	header := headerStyle.Render(truncate(m.outName, m.width-12)) + live
	return header + "\n" + panelStyle.Width(m.width-2).Render(m.view.View())
}

func truncate(s string, n int) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if n <= 1 || len(s) <= n {
		return s
	}
	return s[:n-1] + "…"
}
