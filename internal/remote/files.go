package remote

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"

	sandbox "github.com/docker/sandbox-sdk/go"
)

// Two ways to move bytes. Small transfers run one command that takes its
// input in an environment variable and returns its output whole; large ones
// stream through Pipe.
const (
	// MaxReadFile bounds ReadFile.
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
		cmd.Env = Environ(map[string]string{"CONTENT": base64.StdEncoding.EncodeToString(data)})
		_, err := cmd.Output(ctx)
		return exitErr("write "+path, err)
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
	out, err := box.Command("sh", "-c", `test -f "$1" || { echo "not a regular file" >&2; exit 1; }; head -c "$2" -- "$1"`,
		"sh", path, fmt.Sprint(MaxReadFile+1)).Output(ctx)
	if err := exitErr("read "+path, err); err != nil {
		return nil, err
	}
	if len(out) > MaxReadFile {
		return nil, fmt.Errorf("read %s: larger than %d bytes", path, MaxReadFile)
	}
	return out, nil
}

// exitErr turns a non-zero exit into an error carrying the command's
// stderr, as ExitErr does. Other errors pass through.
func exitErr(what string, err error) error {
	var exit *sandbox.ExitError
	if errors.As(err, &exit) {
		return ExitErr(what, exit.ProcessExit, exit.Stderr)
	}
	return err
}
