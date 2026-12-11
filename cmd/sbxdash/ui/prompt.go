package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	sandbox "github.com/docker/sandbox-sdk/go"
)

// prompt is a small form: a title, some fields, and what to do with the
// values. Every action that needs input is one of the constructors below.
type prompt struct {
	title  string
	fields []textinput.Model
	focus  int
	submit func(m Model, values []string) (Model, tea.Cmd)
}

type field struct{ label, placeholder, value string }

func newPrompt(title string, fields []field, submit func(Model, []string) (Model, tea.Cmd)) *prompt {
	p := &prompt{title: title, submit: submit}
	for i, f := range fields {
		in := textinput.New()
		in.Prompt = labelStyle.Render(f.label)
		in.Placeholder = f.placeholder
		in.SetValue(f.value)
		in.Width = 48
		if i == 0 {
			in.Focus()
		}
		p.fields = append(p.fields, in)
	}
	return p
}

func createPrompt() *prompt {
	return newPrompt("New sandbox", []field{
		{"name", "my-sandbox (empty: let the API pick)", ""},
		{"kit", "docker.io/sbx/shell:latest (empty: default)", ""},
		{"timeout", "1h", "1h"},
	}, func(m Model, v []string) (Model, tea.Cmd) {
		timeout, err := parseDuration(v[2])
		if err != nil {
			return m.fail(err), nil
		}
		return m.say("creating " + v[0] + "…"), m.be.create(strings.TrimSpace(v[0]), strings.TrimSpace(v[1]), timeout)
	})
}

func execPrompt(box *sandbox.Sandbox) *prompt {
	return newPrompt("Run in "+box.DisplayName(), []field{{"command", "uname -a && df -h", ""}},
		func(m Model, v []string) (Model, tea.Cmd) {
			if strings.TrimSpace(v[0]) == "" {
				return m, nil
			}
			return m.say("running " + v[0] + "…"), m.be.exec(box, v[0])
		})
}

func backgroundPrompt(box *sandbox.Sandbox) *prompt {
	return newPrompt("Start in the background in "+box.DisplayName(), []field{{"command", "python3 -m http.server 8000", ""}},
		func(m Model, v []string) (Model, tea.Cmd) {
			if strings.TrimSpace(v[0]) == "" {
				return m, nil
			}
			return m, m.be.startBackground(box, v[0])
		})
}

func renamePrompt(box *sandbox.Sandbox) *prompt {
	return newPrompt("Rename "+box.ID(), []field{{"name", "", box.DisplayName()}},
		func(m Model, v []string) (Model, tea.Cmd) {
			return m.say("renaming…"), m.be.rename(box, strings.TrimSpace(v[0]))
		})
}

func renewPrompt(box *sandbox.Sandbox) *prompt {
	return newPrompt("Renew the timeout of "+box.DisplayName(), []field{{"from now", "1h", "1h"}},
		func(m Model, v []string) (Model, tea.Cmd) {
			d, err := parseDuration(v[0])
			if err != nil || d <= 0 {
				return m.fail(fmt.Errorf("invalid duration %q", v[0])), nil
			}
			return m.say("renewing…"), m.be.renew(box, d)
		})
}

func filterPrompt(current string) *prompt {
	return newPrompt("Filter", []field{{"name or id", "", current}},
		func(m Model, v []string) (Model, tea.Cmd) {
			m.filter = strings.TrimSpace(v[0])
			m.table.SetCursor(0)
			m.refreshRows()
			return m, m.wantDetail()
		})
}

func parseDuration(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	return time.ParseDuration(s)
}

func (m Model) openPrompt(p *prompt) Model {
	m.back, m.mode, m.prompt = m.mode, modePrompt, p
	return m
}

func (m Model) updatePrompt(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	p := m.prompt
	switch msg.String() {
	case "esc":
		m.mode, m.prompt = m.back, nil
		return m, nil
	case "tab", "down", "shift+tab", "up":
		p.fields[p.focus].Blur()
		step := 1
		if s := msg.String(); s == "shift+tab" || s == "up" {
			step = len(p.fields) - 1
		}
		p.focus = (p.focus + step) % len(p.fields)
		return m, p.fields[p.focus].Focus()
	case "enter":
		values := make([]string, len(p.fields))
		for i, f := range p.fields {
			values[i] = f.Value()
		}
		m.mode, m.prompt = m.back, nil
		next, cmd := p.submit(m, values)
		return next, cmd
	}
	var cmd tea.Cmd
	p.fields[p.focus], cmd = p.fields[p.focus].Update(msg)
	return m, cmd
}

func (m Model) viewPrompt() string {
	var b strings.Builder
	b.WriteString(headerStyle.Render(m.prompt.title) + "\n\n")
	for _, f := range m.prompt.fields {
		b.WriteString(f.View() + "\n")
	}
	return modalStyle.Render(strings.TrimRight(b.String(), "\n"))
}

// confirm asks a yes/no question before a destructive action.
type confirm struct {
	question string
	action   string
	box      *sandbox.Sandbox
	yes      tea.Cmd
}

func (m Model) openConfirm(question, action string, box *sandbox.Sandbox, yes tea.Cmd) Model {
	m.back, m.mode = m.mode, modeConfirm
	m.confirm = &confirm{question: question, action: action, box: box, yes: yes}
	return m
}

func (m Model) updateConfirm(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	c := m.confirm
	m.mode, m.confirm = m.back, nil
	if msg.String() != "y" {
		return m.say("cancelled"), nil
	}
	return m.busyWith(c.box, c.action, c.yes)
}

func (m Model) viewConfirm() string {
	return modalStyle.BorderForeground(danger).Render(m.confirm.question + "\n\n" + keyStyle.Render("y") + " yes   " + keyStyle.Render("n") + " no")
}
