// Package toolbox is what an AI model can do in a sandbox: run shell
// commands and read and write files, each bounded so a model cannot hang or
// flood its caller. It knows nothing about the protocol a model speaks; the
// MCP server and the agent are adapters over it.
package toolbox

import (
	"context"
	"fmt"
	"strings"
	"time"

	sandbox "github.com/docker/sandbox-sdk/go"

	"github.com/docker/sandbox-sdk-samples/internal/remote"
)

// Workdir is where commands run and relative paths resolve.
const Workdir = "/home/agent/workspace"

// DefaultLimits suit a model's context window and patience.
var DefaultLimits = remote.Limits{Timeout: 2 * time.Minute, MaxOutput: 64 << 10}

type BashInput struct {
	Command string `json:"command" jsonschema:"the shell command to run with bash, in the workspace directory"`
}

type BashOutput struct {
	Stdout    string `json:"stdout"`
	Stderr    string `json:"stderr"`
	ExitCode  int    `json:"exit_code"`
	TimedOut  bool   `json:"timed_out,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
}

type ReadFileInput struct {
	Path string `json:"path" jsonschema:"file to read, absolute or relative to the workspace"`
}

type ReadFileOutput struct {
	Content string `json:"content"`
}

type WriteFileInput struct {
	Path    string `json:"path" jsonschema:"file to write, absolute or relative to the workspace; parent directories are created"`
	Content string `json:"content" jsonschema:"the full new content of the file"`
}

type WriteFileOutput struct {
	Bytes int `json:"bytes"`
}

// Descriptions shared by every frontend, so the model gets the same guidance.
const (
	BashDescription      = "Run a bash command in an isolated Linux sandbox (Debian, python3, git, curl, jq; sudo available) and get its stdout, stderr and exit code. Commands time out after 2 minutes; output is capped at 64 KiB per stream."
	ReadFileDescription  = "Read a text file from the sandbox."
	WriteFileDescription = "Create or overwrite a file in the sandbox."
)

type Toolbox struct {
	Limits remote.Limits
}

func New() Toolbox { return Toolbox{Limits: DefaultLimits} }

func (t Toolbox) Bash(ctx context.Context, box *sandbox.Sandbox, in BashInput) (BashOutput, error) {
	if strings.TrimSpace(in.Command) == "" {
		return BashOutput{}, fmt.Errorf("empty command")
	}
	res, err := remote.RunLimited(ctx, box, remote.Command{Argv: []string{"bash", "-c", in.Command}, Dir: Workdir}, nil, t.Limits)
	if err != nil {
		return BashOutput{}, err
	}
	return BashOutput{
		Stdout: string(res.Stdout), Stderr: string(res.Stderr), ExitCode: res.ExitCode,
		TimedOut: res.TimedOut, Truncated: res.Truncated,
	}, nil
}

func (t Toolbox) ReadFile(ctx context.Context, box *sandbox.Sandbox, in ReadFileInput) (ReadFileOutput, error) {
	data, err := remote.ReadFile(ctx, box, resolve(in.Path))
	return ReadFileOutput{Content: string(data)}, err
}

func (t Toolbox) WriteFile(ctx context.Context, box *sandbox.Sandbox, in WriteFileInput) (WriteFileOutput, error) {
	err := remote.WriteFile(ctx, box, resolve(in.Path), []byte(in.Content))
	return WriteFileOutput{Bytes: len(in.Content)}, err
}

func resolve(path string) string {
	if strings.HasPrefix(path, "/") {
		return path
	}
	return Workdir + "/" + path
}

// Text renders a command's outcome the way a model reads it best.
func (o BashOutput) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "exit code: %d", o.ExitCode)
	if o.TimedOut {
		b.WriteString(" (timed out)")
	}
	if o.Truncated {
		b.WriteString(" (output truncated)")
	}
	if o.Stdout != "" {
		b.WriteString("\n<stdout>\n" + o.Stdout + "\n</stdout>")
	}
	if o.Stderr != "" {
		b.WriteString("\n<stderr>\n" + o.Stderr + "\n</stderr>")
	}
	return b.String()
}
