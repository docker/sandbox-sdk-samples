package ui

import (
	"context"
	"fmt"
	"io"
	"os"

	tea "github.com/charmbracelet/bubbletea"
	sandbox "github.com/docker/sandbox-sdk/go"

	"github.com/docker/sandbox-sdk-samples/internal/termconsole"
)

// shellCmd is a tea.ExecCommand: Bubble Tea releases the terminal, Run
// attaches it to a shell on a pseudo-terminal in the sandbox until the
// shell exits, then Bubble Tea takes the terminal back.
type shellCmd struct {
	ctx context.Context
	box *sandbox.Sandbox
	out io.Writer
}

func (c *shellCmd) SetStdin(io.Reader)    {}
func (c *shellCmd) SetStdout(w io.Writer) { c.out = w }
func (c *shellCmd) SetStderr(io.Writer)   {}

func (c *shellCmd) Run() error {
	console, err := termconsole.Open(os.Stdin, os.Stdout)
	if err != nil {
		return err
	}
	// Closing stops reading stdin, so Bubble Tea gets every key back.
	defer func() { _ = console.Close() }()

	fmt.Fprintf(c.out, "\033[2J\033[H\033[2m── shell in %s · exit or Ctrl-D to return ──\033[0m\r\n", c.box)
	proc, err := c.box.Command("bash", "-l").Start(c.ctx, sandbox.WithProcessPTY(console.Size()), sandbox.WithProcessTag("shell"))
	if err != nil {
		return err
	}
	_, err = proc.AttachConsole(c.ctx, console)
	return err
}

func (b backend) shell(box *sandbox.Sandbox) tea.Cmd {
	return tea.Exec(&shellCmd{ctx: b.ctx, box: box}, func(err error) tea.Msg { return shellDoneMsg{err: err} })
}
