package ui

import (
	"context"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	sandbox "github.com/docker/sandbox-sdk/go"
)

func update(t *testing.T, m Model, msg tea.Msg) (Model, tea.Cmd) {
	t.Helper()
	next, cmd := m.Update(msg)
	return next.(Model), cmd
}

// The processes screen opens empty and its rows arrive later, as they do live.
func TestEnterOnAProcessThatArrivedAfterOpeningOpensItsOutput(t *testing.T) {
	box := &sandbox.Sandbox{}
	m, _ := update(t, New(context.Background(), nil, "test"), tea.WindowSizeMsg{Width: 120, Height: 40})
	m.mode, m.procBox = modeProcs, box
	m.refreshProcRows()
	m, _ = update(t, m, processesMsg{sandboxID: box.ID(), procs: []*sandbox.Process{{}}})

	m, cmd := update(t, m, tea.KeyMsg{Type: tea.KeyEnter})

	if m.mode != modeOutput || cmd == nil {
		t.Fatalf("mode = %v, cmd nil = %v; want the output viewer and a read", m.mode, cmd == nil)
	}
}

func TestTheSandboxListSelectsTheFirstRowOnceRowsArriveAfterAnEmptyList(t *testing.T) {
	m, _ := update(t, New(context.Background(), nil, "test"), tea.WindowSizeMsg{Width: 120, Height: 40})
	m, _ = update(t, m, sandboxesMsg{})
	m, _ = update(t, m, sandboxesMsg{boxes: []*sandbox.Sandbox{{}}})

	if m.selected() == nil {
		t.Fatal("no sandbox selected")
	}
}
