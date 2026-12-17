package main

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	sandbox "github.com/docker/sandbox-sdk/go"
)

func TestLocalSessionStartsInstalledLauncherWithoutPreviewCommands(t *testing.T) {
	dir, err := os.MkdirTemp("", "store-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "sandboxd.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	size := sandbox.ProcessTerminalSize{Rows: 24, Cols: 80}
	api := &httptest.Server{
		Listener: listener,
		Config: &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.Method + " " + r.URL.Path {
			case "GET /v0/features":
				_, _ = io.WriteString(w, `{"actions":{"sandbox.get":{"served":true},"process.start":{"served":true},"kit.resolve":{"served":true}}}`)
			case "GET /v0/sandboxes/sbx1":
				_, _ = io.WriteString(w, `{"id":"sbx1","status":"running"}`)
			case "POST /v0/kits/resolve":
				t.Error("local session requested a kit preview")
				_, _ = io.WriteString(w, `{"commands":{}}`)
			case "POST /v0/sandboxes/sbx1/processes":
				var start struct {
					Cmd []string
					PTY struct {
						InitialSize sandbox.ProcessTerminalSize `json:"initial_size"`
					}
				}
				want := []string{"/bin/sh", "-c", localKitLauncher, "sbx-agent", "/usr/local/lib/sandbox/start-agent"}
				if err := json.NewDecoder(r.Body).Decode(&start); err != nil || !slices.Equal(start.Cmd, want) || start.PTY.InitialSize != size {
					t.Errorf("unexpected process start request: %+v, decode error: %v", start, err)
				}
				w.WriteHeader(http.StatusCreated)
				_, _ = io.WriteString(w, `{"id":"p1","status":"running","last_stream_sequence":"0"}`)
			default:
				t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
				w.WriteHeader(http.StatusBadRequest)
			}
		})},
	}
	api.Start()
	t.Cleanup(api.Close)
	client, err := sandbox.NewLocalClient(sandbox.WithLocalSocketPath(socket))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"claude", "codex", "opencode", "shell"} {
		t.Run(id, func(t *testing.T) {
			key := id + "/local"
			existing := run{Kit: id, Target: "local", SandboxID: "sbx1"}
			s := store{
				path:   filepath.Join(t.TempDir(), "wallet.json"),
				wallet: wallet{Runs: map[string]run{key: existing}},
			}
			k := kit{ID: id, Ref: "oci://docker.io/sbx/" + id + ":latest"}
			process, err := s.sessionProcess(t.Context(), client, k, key, existing, size, false)
			if err != nil {
				t.Fatal(err)
			}
			if process.ID() != "p1" || s.wallet.Runs[key].ProcessID != "p1" {
				t.Fatalf("started process %q, saved process %q", process.ID(), s.wallet.Runs[key].ProcessID)
			}
		})
	}
}

func TestLocalKitLauncher(t *testing.T) {
	if _, err := os.Stat("/bin/bash"); err != nil {
		t.Skip("requires /bin/bash")
	}
	t.Run("OpenCode uses the installed launcher", func(t *testing.T) {
		launcher := filepath.Join(t.TempDir(), "start-agent")
		if err := os.WriteFile(launcher, []byte("printf '%s' 'OpenCode launcher ran'\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(t.Context(), "/bin/sh", "-c", localKitLauncher, "sbx-agent", launcher)
		output, err := cmd.CombinedOutput()
		if err != nil || string(output) != "OpenCode launcher ran" {
			t.Fatalf("launcher output = %q, err = %v", output, err)
		}
	})
	t.Run("Shell opens Bash without an installed launcher", func(t *testing.T) {
		launcher := filepath.Join(t.TempDir(), "start-agent")
		cmd := exec.CommandContext(t.Context(), "/bin/sh", "-c", localKitLauncher, "sbx-agent", launcher)
		cmd.Stdin = strings.NewReader("test -n \"$BASH_VERSION\" && printf '%s' 'Bash is accepting commands'\n")
		output, err := cmd.CombinedOutput()
		if err != nil || string(output) != "Bash is accepting commands" {
			t.Fatalf("shell output = %q, err = %v", output, err)
		}
	})
}
