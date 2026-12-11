package services

import (
	"context"
	"time"

	"github.com/docker/sandbox-sdk-samples/internal/arena"
	sandbox "github.com/docker/sandbox-sdk/go"
)

// FleetService lists and manages the arena's sandboxes.
type FleetService struct {
	fleet *arena.Fleet
}

// NewFleetService manages the sandboxes client reaches.
func NewFleetService(client *sandbox.Client) *FleetService {
	return &FleetService{fleet: arena.NewFleet(client)}
}

// List returns the arena's sandboxes, newest first.
func (s *FleetService) List(ctx context.Context) ([]arena.SandboxRow, error) {
	return s.fleet.List(ctx)
}

// Processes lists a sandbox's recent processes.
func (s *FleetService) Processes(ctx context.Context, id string) ([]arena.ProcessRow, error) {
	return s.fleet.Processes(ctx, id)
}

// Stop stops a sandbox.
func (s *FleetService) Stop(ctx context.Context, id string) error { return s.fleet.Stop(ctx, id) }

// Start starts a stopped sandbox.
func (s *FleetService) Start(ctx context.Context, id string) error { return s.fleet.Start(ctx, id) }

// Renew gives a sandbox the given number of minutes from now.
func (s *FleetService) Renew(ctx context.Context, id string, minutes int) error {
	return s.fleet.Renew(ctx, id, time.Duration(minutes)*time.Minute)
}

// Delete deletes sandboxes.
func (s *FleetService) Delete(ctx context.Context, ids []string) error {
	return s.fleet.Delete(ctx, ids...)
}
