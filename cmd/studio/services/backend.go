package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	sandbox "github.com/docker/sandbox-sdk/go"
	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/docker/sandbox-sdk-samples/internal/sbx"
)

// BackendStatus says which backend Studio talks to and whether it answers.
type BackendStatus struct {
	Target string `json:"target"` // "cloud" or "local"
	OK     bool   `json:"ok"`
	Error  string `json:"error,omitempty"`
}

// BackendService picks the backend, cloud or the local daemon, and
// remembers the choice for the next launch.
type BackendService struct {
	hub *Hub

	mu     sync.Mutex
	status BackendStatus
}

func NewBackendService(hub *Hub, initErr error) *BackendService {
	s := &BackendService{hub: hub, status: BackendStatus{Target: string(hub.Target())}}
	if initErr != nil {
		s.status.Error = describeBackendError(hub.Target(), initErr)
	}
	return s
}

// ServiceStartup checks the backend Studio started on, so the sidebar shows
// at once whether it answers.
func (s *BackendService) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	go func() {
		client, err := s.hub.Client()
		if err == nil {
			err = probe(ctx, client)
		}
		s.set(BackendStatus{Target: string(s.hub.Target()), OK: err == nil, Error: describeBackendError(s.hub.Target(), err)})
	}()
	return nil
}

func (s *BackendService) Current() BackendStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

// Use switches to target after checking that it answers. When it does not,
// Studio stays on the backend it had and the error says why.
func (s *BackendService) Use(ctx context.Context, target string) (BackendStatus, error) {
	t := sbx.Target(target)
	client, err := sbx.NewClientFor(t)
	if err == nil {
		err = probe(ctx, client)
	}
	if err != nil {
		return s.Current(), errors.New(describeBackendError(t, err))
	}
	s.hub.Switch(t, client)
	if err := saveSettings(settings{Backend: t}); err != nil {
		return s.Current(), fmt.Errorf("switched, but could not remember the choice: %w", err)
	}
	st := BackendStatus{Target: target, OK: true}
	s.set(st)
	return st, nil
}

func (s *BackendService) set(st BackendStatus) {
	s.mu.Lock()
	s.status = st
	s.mu.Unlock()
	s.hub.Emit(EventBackend, st)
}

// probe reads the deployment's features: the cheapest call that proves a
// backend serves the API to us.
func probe(ctx context.Context, client *sandbox.Client) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	_, err := client.Features.Get(ctx)
	return err
}

// describeBackendError says what to do about a backend that does not answer.
func describeBackendError(t sbx.Target, err error) string {
	if err == nil {
		return ""
	}
	var apiErr *sandbox.Error
	if t == sbx.Local && errors.As(err, &apiErr) && apiErr.StatusCode == 404 {
		return "The local sandbox daemon runs but does not serve the sandbox API. Enable its settings " +
			"platform.allowExperimentalFeatures and feature.public-api, then restart it."
	}
	if t == sbx.Local {
		return "The local sandbox daemon does not answer: " + uiError(err).Error()
	}
	return "Docker Cloud does not answer: " + uiError(err).Error()
}

// settings is what Studio remembers between launches.
type settings struct {
	Backend sbx.Target `json:"backend"`
}

func settingsPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "sandbox-studio", "settings.json"), nil
}

// InitialTarget is the backend to start on: the one chosen last time, else
// the one the environment names (SBX_LOCAL, SBX_SOCKET), else cloud.
func InitialTarget() sbx.Target {
	if p, err := settingsPath(); err == nil {
		if data, err := os.ReadFile(p); err == nil {
			var s settings
			if json.Unmarshal(data, &s) == nil && (s.Backend == sbx.Cloud || s.Backend == sbx.Local) {
				return s.Backend
			}
		}
	}
	return sbx.TargetFromEnv()
}

func saveSettings(s settings) error {
	p, err := settingsPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	data, _ := json.MarshalIndent(s, "", "  ")
	return os.WriteFile(p, data, 0o600)
}
