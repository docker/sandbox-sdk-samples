// Package termconsole is a sandbox.Console for the local terminal that
// reads stdin only while it is open. sandbox.CurrentConsole() reads stdin
// for the rest of the program once attached, which is right for a CLI that
// only ever runs a shell, and wrong for a TUI that needs its keyboard back
// when the shell exits. Open a Console per attach and Close it afterwards.
package termconsole

import (
	"errors"
	"io"
	"os"

	sandbox "github.com/docker/sandbox-sdk/go"
	"github.com/muesli/cancelreader"
	"golang.org/x/term"
)

// Console is a pointer type, so it is comparable as the SDK requires.
type Console struct {
	in  cancelreader.CancelReader
	inF *os.File
	out *os.File
}

var _ sandbox.Console = (*Console)(nil)

// Open returns a console on in and out, typically os.Stdin and os.Stdout.
func Open(in, out *os.File) (*Console, error) {
	cr, err := cancelreader.NewReader(in)
	if err != nil {
		return nil, err
	}
	return &Console{in: cr, inF: in, out: out}, nil
}

// Close stops reading: a Read in flight returns an error, as the SDK
// expects of a closed console.
func (c *Console) Close() error {
	c.in.Cancel()
	return c.in.Close()
}

func (c *Console) Read(p []byte) (int, error) {
	n, err := c.in.Read(p)
	if err == cancelreader.ErrCanceled {
		err = io.EOF
	}
	return n, err
}

func (c *Console) Write(p []byte) (int, error) { return c.out.Write(p) }

func (c *Console) Size() sandbox.ProcessTerminalSize {
	cols, rows, err := term.GetSize(int(c.out.Fd()))
	if err != nil {
		return sandbox.ProcessTerminalSize{Rows: 24, Cols: 80}
	}
	return sandbox.ProcessTerminalSize{Rows: rows, Cols: cols}
}

func (c *Console) MakeRaw() (func() error, error) {
	restoreOutput := enableVirtualTerminalOutput(c.out)
	fd := int(c.inF.Fd())
	if !term.IsTerminal(fd) {
		return restoreOutput, nil
	}
	state, err := term.MakeRaw(fd)
	if err != nil {
		return nil, errors.Join(err, restoreOutput())
	}
	return func() error { return errors.Join(term.Restore(fd, state), restoreOutput()) }, nil
}
