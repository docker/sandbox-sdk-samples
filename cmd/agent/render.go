package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/docker/sandbox-sdk-samples/internal/agent"
)

var (
	toolStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("39"))
	resultStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("245"))
	errStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("203"))
)

// printer renders an agent's events on a terminal.
func printer(w io.Writer) agent.Sink {
	return func(e agent.Event) {
		switch e.Kind {
		case agent.EventText:
			fmt.Fprintln(w, e.Text)
		case agent.EventToolCall:
			fmt.Fprintln(w, toolStyle.Render("▶ "+e.Tool+" "+clip(e.Summary, 3)))
		case agent.EventToolResult:
			if e.IsError {
				fmt.Fprintln(w, errStyle.Render("  ✗ "+e.Text))
				return
			}
			fmt.Fprintln(w, resultStyle.Render(indent(clip(e.Text, 12))))
		}
	}
}

func clip(s string, maxLines int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) <= maxLines {
		return strings.Join(lines, "\n")
	}
	return strings.Join(lines[:maxLines], "\n") + fmt.Sprintf("\n… (%d more lines)", len(lines)-maxLines)
}

func indent(s string) string {
	return "  " + strings.ReplaceAll(s, "\n", "\n  ")
}
