package ui

import (
	"github.com/charmbracelet/bubbles/table"
	"github.com/charmbracelet/lipgloss"
	sandbox "github.com/docker/sandbox-sdk/go"
)

var (
	accent  = lipgloss.Color("39")
	subtle  = lipgloss.Color("241")
	danger  = lipgloss.Color("203")
	success = lipgloss.Color("42")
	warning = lipgloss.Color("214")

	titleStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("231")).Background(accent).Padding(0, 1)
	dimStyle    = lipgloss.NewStyle().Foreground(subtle)
	errorStyle  = lipgloss.NewStyle().Foreground(danger)
	okStyle     = lipgloss.NewStyle().Foreground(success)
	keyStyle    = lipgloss.NewStyle().Foreground(accent).Bold(true)
	labelStyle  = lipgloss.NewStyle().Foreground(subtle).Width(12)
	panelStyle  = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(subtle).Padding(0, 1)
	modalStyle  = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(accent).Padding(1, 2)
	headerStyle = lipgloss.NewStyle().Bold(true).Foreground(accent)
)

func statusStyle(s sandbox.SandboxStatus) lipgloss.Style {
	switch s {
	case sandbox.SandboxStatusRunning:
		return okStyle
	case sandbox.SandboxStatusFailed, sandbox.SandboxStatusDegraded:
		return errorStyle
	case sandbox.SandboxStatusStopped:
		return dimStyle
	default:
		return lipgloss.NewStyle().Foreground(warning)
	}
}

func statusIcon(s sandbox.SandboxStatus) string {
	switch s {
	case sandbox.SandboxStatusRunning:
		return "●"
	case sandbox.SandboxStatusStopped:
		return "○"
	case sandbox.SandboxStatusFailed, sandbox.SandboxStatusDegraded:
		return "✗"
	default:
		return "◌"
	}
}

func tableStyles() table.Styles {
	s := table.DefaultStyles()
	s.Header = s.Header.BorderStyle(lipgloss.NormalBorder()).BorderForeground(subtle).BorderBottom(true).Bold(true).Foreground(accent)
	s.Selected = s.Selected.Foreground(lipgloss.Color("231")).Background(lipgloss.Color("24")).Bold(false)
	return s
}
