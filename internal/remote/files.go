package remote

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"

	sandbox "github.com/docker/sandbox-sdk/go"
)

// Two ways to move bytes, with different costs. Exec is one HTTP request,
// but carries no stdin and caps output (4 MiB on Cloud). Pipe streams both
// ways, but each call is a process start plus a WebSocket upgrade, slower
// and counted against the API's rate limits. Small transfers use Exec;
// large ones Pipe.
const (
	// MaxReadFile bounds ReadFile, under the Exec output cap.
	MaxReadFile = 3 << 20
	// inlineWrite is the largest write that travels in an environment
	// variable (base64 grows it by a third; Linux caps one at 128 KiB).
	inlineWrite = 64 << 10
)

// WriteFile writes data to path inside box, creating parent directories.
func WriteFile(ctx context.Context, box *sandbox.Sandbox, path string, data []byte) error {
	const mkdir = `mkdir -p "$(dirname "$1")" && `
	if len(data) <= inlineWrite {
		cmd := box.Command("sh", "-c", mkdir+`printf '%s' "$CONTENT" | base64 -d > "$1"`, "sh", path)
		cmd.Env = map[string]string{"CONTENT": base64.StdEncoding.EncodeToString(data)}
		return execErr(ctx, "write "+path, cmd)
	}
	var stderr bytes.Buffer
	c := Command{Argv: []string{"sh", "-c", mkdir + `cat > "$1"`, "sh", path}}
	exit, err := Pipe(ctx, box, c, bytes.NewReader(data), nil, &stderr)
	if err != nil {
		return err
	}
	return ExitErr("write "+path, exit, stderr.Bytes())
}

// ReadFile reads path inside box, at most MaxReadFile bytes.
func ReadFile(ctx context.Context, box *sandbox.Sandbox, path string) ([]byte, error) {
	// head -c bounds what crosses the wire; one extra byte detects truncation.
	res, err := box.Command("sh", "-c", `test -f "$1" || { echo "not a regular file" >&2; exit 1; }; head -c "$2" -- "$1"`,
		"sh", path, fmt.Sprint(MaxReadFile+1)).Exec(ctx)
	if err != nil {
		return nil, err
	}
	if err := ExitErr("read "+path, sandbox.ProcessExit{ExitCode: res.ExitCode}, res.Stderr); err != nil {
		return nil, err
	}
	if len(res.Stdout) > MaxReadFile || res.Incomplete {
		return nil, fmt.Errorf("read %s: larger than %d bytes", path, MaxReadFile)
	}
	return res.Stdout, nil
}

// execErr runs a command that prints nothing useful and reports a non-zero
// exit as an error carrying its stderr.
func execErr(ctx context.Context, what string, cmd *sandbox.Cmd) error {
	res, err := cmd.Exec(ctx)
	if err != nil {
		return err
	}
	return ExitErr(what, sandbox.ProcessExit{ExitCode: res.ExitCode}, res.Stderr)
}
