package sbx

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	sandbox "github.com/docker/sandbox-sdk/go"
)

var environmentVariables = []string{
	"DOCKER_API_USERNAME",
	"DOCKER_API_PAT",
	"DOCKER_API_TOKEN",
	"DOCKER_API_BASE_URL",
	"DOCKER_HUB_LOGIN_URL",
	"SBX_LOCAL",
	"SBX_SOCKET",
}

func cleanEnvironment(t *testing.T, set map[string]string) {
	t.Helper()
	for _, name := range environmentVariables {
		t.Setenv(name, set[name])
	}
}

func TestTargetFromEnv(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want Target
	}{
		{"nothing set", nil, Cloud},
		{"SBX_LOCAL", map[string]string{"SBX_LOCAL": "1"}, Local},
		{"SBX_SOCKET", map[string]string{"SBX_SOCKET": "/tmp/sandboxd.sock"}, Local},
		{"credentials do not change the target", map[string]string{"DOCKER_API_TOKEN": "token"}, Cloud},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cleanEnvironment(t, tt.env)
			if got := TargetFromEnv(); got != tt.want {
				t.Fatalf("TargetFromEnv() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestNewClientForCloudWithoutCredentialsNamesWhatToSet(t *testing.T) {
	cleanEnvironment(t, nil)

	_, err := NewClientFor(Cloud)

	if !errors.Is(err, errNoCredentials) {
		t.Fatalf("err = %v, want errNoCredentials", err)
	}
	for _, name := range []string{"DOCKER_API_USERNAME", "DOCKER_API_PAT", "DOCKER_API_TOKEN", "SBX_LOCAL=1", "SBX_SOCKET"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error %q does not name %s", err, name)
		}
	}
}

func TestNewClientForCloudCredentials(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		wantErr string
	}{
		{"username and PAT", map[string]string{"DOCKER_API_USERNAME": "user", "DOCKER_API_PAT": "pat"}, ""},
		{"static token", map[string]string{"DOCKER_API_TOKEN": "token"}, ""},
		{"username without PAT", map[string]string{"DOCKER_API_USERNAME": "user"}, "DOCKER_API_PAT"},
		{"PAT without username", map[string]string{"DOCKER_API_PAT": "pat"}, "DOCKER_API_USERNAME"},
		{"token wins over a partial PAT pair", map[string]string{"DOCKER_API_TOKEN": "token", "DOCKER_API_USERNAME": "user"}, ""},
		{"token wins over a full PAT pair", map[string]string{"DOCKER_API_TOKEN": "token", "DOCKER_API_USERNAME": "user", "DOCKER_API_PAT": "pat"}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cleanEnvironment(t, tt.env)

			client, err := NewClientFor(Cloud)

			if tt.wantErr == "" {
				if err != nil || client == nil {
					t.Fatalf("NewClientFor(Cloud) = %v, %v, want a client", client, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("err = %v, want it to name %s", err, tt.wantErr)
			}
		})
	}
}

func TestNewClientForCloudDeployment(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		wantErr string
	}{
		{"token with a custom API URL", map[string]string{"DOCKER_API_TOKEN": "token", "DOCKER_API_BASE_URL": "https://api.example.com"}, ""},
		{"PAT with both URLs", map[string]string{"DOCKER_API_USERNAME": "user", "DOCKER_API_PAT": "pat", "DOCKER_API_BASE_URL": "https://api.example.com", "DOCKER_HUB_LOGIN_URL": "https://login.example.com"}, ""},
		{"PAT with only a login URL uses the production API", map[string]string{"DOCKER_API_USERNAME": "user", "DOCKER_API_PAT": "pat", "DOCKER_HUB_LOGIN_URL": "https://login.example.com"}, ""},
		{"PAT with only an API URL needs a login URL", map[string]string{"DOCKER_API_USERNAME": "user", "DOCKER_API_PAT": "pat", "DOCKER_API_BASE_URL": "https://api.example.com"}, "login URL"},
		{"plain HTTP API URL", map[string]string{"DOCKER_API_TOKEN": "token", "DOCKER_API_BASE_URL": "http://api.example.com"}, "https"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cleanEnvironment(t, tt.env)

			client, err := NewClientFor(Cloud)

			if tt.wantErr == "" {
				if err != nil || client == nil {
					t.Fatalf("NewClientFor(Cloud) = %v, %v, want a client", client, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("err = %v, want it to mention %q", err, tt.wantErr)
			}
		})
	}
}

func TestNewClientForPassesCallerOptionsToBothTargets(t *testing.T) {
	cleanEnvironment(t, map[string]string{"DOCKER_API_TOKEN": "token", "SBX_SOCKET": filepath.Join(t.TempDir(), "sandboxd.sock")})
	negative := sandbox.WithClientPollInterval(-time.Second)

	for _, target := range []Target{Cloud, Local} {
		if _, err := NewClientFor(target, negative); err == nil {
			t.Errorf("NewClientFor(%s) ignored the caller's option", target)
		}
	}
}

func TestNewClientForCloudIgnoresLocalVariables(t *testing.T) {
	cleanEnvironment(t, map[string]string{"SBX_LOCAL": "1", "DOCKER_API_TOKEN": "token"})

	if _, err := NewClientFor(Cloud); err != nil {
		t.Fatal(err)
	}
}

func TestNewClientForLocalNeedsNoCredentials(t *testing.T) {
	cleanEnvironment(t, map[string]string{"SBX_SOCKET": filepath.Join(t.TempDir(), "sandboxd.sock")})

	if _, err := NewClient(); err != nil {
		t.Fatal(err)
	}
}

func TestNewClientForUnknownTarget(t *testing.T) {
	if _, err := NewClientFor("elsewhere"); err == nil {
		t.Fatal("want an error for an unknown target")
	}
}
