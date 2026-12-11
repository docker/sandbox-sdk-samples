package arena

import (
	"context"
	"strings"
	"sync"
	"time"

	sandbox "github.com/docker/sandbox-sdk/go"
)

// Fleet manages the arena's sandboxes, across races and app restarts.
type Fleet struct {
	client *sandbox.Client
}

// NewFleet manages the sandboxes the client reaches.
func NewFleet(client *sandbox.Client) *Fleet { return &Fleet{client: client} }

// SandboxRow is one sandbox of the arena.
type SandboxRow struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"createdAt"`
	RaceID    string    `json:"raceId"`
	AgentID   string    `json:"agentId"`
	Kits      []string  `json:"kits"`
}

// ProcessRow is one process of a sandbox.
type ProcessRow struct {
	ID        string    `json:"id"`
	Tag       string    `json:"tag"`
	Label     string    `json:"label"`
	Status    string    `json:"status"`
	ExitCode  *int      `json:"exitCode,omitempty"`
	PID       int       `json:"pid"`
	CreatedAt time.Time `json:"createdAt"`
}

// List returns the arena's sandboxes, newest first, recognised by their display name.
func (f *Fleet) List(ctx context.Context) ([]SandboxRow, error) {
	rows := []SandboxRow{}
	for box, err := range f.client.Sandboxes.List(ctx, sandbox.SandboxListOptions{OrderBy: sandbox.SandboxOrderCreatedAtDesc}) {
		if err != nil {
			return rows, err
		}
		info := box.Info()
		if !strings.HasPrefix(info.DisplayName, SandboxPrefix) {
			continue
		}
		row := SandboxRow{ID: info.ID, Name: info.DisplayName, Status: string(info.Status), CreatedAt: info.CreatedAt}
		if race, agent, ok := strings.Cut(strings.TrimPrefix(info.DisplayName, SandboxPrefix), "-"); ok {
			row.RaceID, row.AgentID = race, agent
		}
		for _, k := range info.Kits {
			row.Kits = append(row.Kits, k.Name)
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// Processes lists a sandbox's most recent processes.
func (f *Fleet) Processes(ctx context.Context, id string) ([]ProcessRow, error) {
	box, err := f.client.Sandboxes.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	page, err := box.ListProcessesPage(ctx, sandbox.ProcessListOptions{OrderBy: sandbox.ProcessOrderCreatedAtDesc, Limit: 50}, "")
	if err != nil {
		return nil, err
	}
	rows := []ProcessRow{}
	for _, p := range page.Items {
		info := p.Info()
		rows = append(rows, ProcessRow{ID: info.ID, Tag: info.Tag, Label: info.Label, Status: string(info.Status), ExitCode: info.ExitCode, PID: info.PID, CreatedAt: info.CreatedAt})
	}
	return rows, nil
}

// Stop stops a sandbox; its files are kept until it is started again or deleted.
func (f *Fleet) Stop(ctx context.Context, id string) error {
	box, err := f.client.Sandboxes.Get(ctx, id)
	if err != nil {
		return err
	}
	return box.Stop(ctx)
}

// Start starts a stopped sandbox.
func (f *Fleet) Start(ctx context.Context, id string) error {
	box, err := f.client.Sandboxes.Get(ctx, id)
	if err != nil {
		return err
	}
	return box.Start(ctx)
}

// Renew pushes a sandbox's deadline out by d from now.
func (f *Fleet) Renew(ctx context.Context, id string, d time.Duration) error {
	box, err := f.client.Sandboxes.Get(ctx, id)
	if err != nil {
		return err
	}
	return box.RenewTimeout(ctx, d)
}

// Delete deletes sandboxes by id, in parallel, without waiting for the deletes to complete.
func (f *Fleet) Delete(ctx context.Context, ids ...string) error {
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		first error
	)
	for _, id := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// The delete goes on server side; there is nothing to wait for.
			_, err := f.client.Sandboxes.BeginDelete(ctx, id)
			if err == nil {
				return
			}
			mu.Lock()
			if first == nil {
				first = err
			}
			mu.Unlock()
		}()
	}
	wg.Wait()
	return first
}
