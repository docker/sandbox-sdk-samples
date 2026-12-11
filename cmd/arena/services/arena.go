package services

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/docker/sandbox-sdk-samples/internal/arena"
	sandbox "github.com/docker/sandbox-sdk/go"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// ArenaService runs one race at a time and answers questions about it.
type ArenaService struct {
	client *sandbox.Client
	judge  arena.Judge
	fleet  *arena.Fleet

	mu     sync.Mutex
	race   *arena.Race
	cancel context.CancelFunc
	done   chan struct{}
}

// NewArenaService races with client and has judge rank the results.
func NewArenaService(client *sandbox.Client, judge arena.Judge) *ArenaService {
	return &ArenaService{client: client, judge: judge, fleet: arena.NewFleet(client)}
}

// Catalog lists the agents that can compete.
func (s *ArenaService) Catalog() []arena.Agent { return arena.Catalog() }

// JudgeName names who will judge.
func (s *ArenaService) JudgeName() string { return s.judge.Name() }

// Preflight checks the deployment and the account's credentials without creating anything.
func (s *ArenaService) Preflight(ctx context.Context) arena.Preflight {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	return arena.RunPreflight(ctx, s.client)
}

// StartRace starts a race and returns at once; its progress arrives as events.
// The sandboxes of the previous race are deleted.
func (s *ArenaService) StartRace(cfg arena.Config) (arena.RaceView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.done != nil {
		select {
		case <-s.done:
		default:
			return arena.RaceView{}, errors.New("a race is already running")
		}
	}
	race, err := arena.NewRace(s.client, s.judge, raceEvents{}, cfg)
	if err != nil {
		return arena.RaceView{}, err
	}
	if s.race != nil {
		go s.deleteSandboxes(s.race.Sandboxes())
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.race, s.cancel, s.done = race, cancel, make(chan struct{})
	go func(done chan struct{}) {
		defer close(done)
		race.Run(ctx)
	}(s.done)
	return race.View(), nil
}

// CancelRace ends the race; its sandboxes stay for inspection until the next race or quit.
func (s *ArenaService) CancelRace() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		s.cancel()
	}
}

// Current is the latest race, nil before the first.
func (s *ArenaService) Current() *arena.RaceView {
	race := s.current()
	if race == nil {
		return nil
	}
	v := race.View()
	return &v
}

// StopLane calls time on one agent; what it did so far is still verified and judged.
func (s *ArenaService) StopLane(ctx context.Context, laneID string) error {
	race, err := s.requireRace()
	if err != nil {
		return err
	}
	return race.StopLane(ctx, laneID)
}

// LaneEvents are the events a lane recorded so far, to rebuild its timeline.
func (s *ArenaService) LaneEvents(laneID string) ([]arena.Event, error) {
	race, err := s.requireRace()
	if err != nil {
		return nil, err
	}
	return race.Events(laneID)
}

// RawLog is what a lane's agent printed besides its events.
func (s *ArenaService) RawLog(laneID string) (string, error) {
	race, err := s.requireRace()
	if err != nil {
		return "", err
	}
	return race.RawLog(laneID)
}

// Patch is a lane's diff.
func (s *ArenaService) Patch(laneID string) (string, error) {
	race, err := s.requireRace()
	if err != nil {
		return "", err
	}
	return race.Patch(laneID)
}

// SavePatch asks where to save a lane's diff and writes it there. An empty path means the person cancelled.
func (s *ArenaService) SavePatch(laneID string) (string, error) {
	race, err := s.requireRace()
	if err != nil {
		return "", err
	}
	patch, err := race.Patch(laneID)
	if err != nil {
		return "", err
	}
	path, err := application.Get().Dialog.SaveFile().
		SetMessage("Save the winning diff").
		SetFilename(fmt.Sprintf("arena-%s-%s.patch", race.ID(), laneID)).
		AddFilter("Patch", "*.patch;*.diff").
		CanCreateDirectories(true).
		PromptForSingleSelection()
	if err != nil || path == "" {
		return "", err
	}
	return path, os.WriteFile(path, []byte(patch), 0o644)
}

// CopyPatch puts a lane's diff on the clipboard.
func (s *ArenaService) CopyPatch(laneID string) error {
	patch, err := s.Patch(laneID)
	if err != nil {
		return err
	}
	if !application.Get().Clipboard.SetText(patch) {
		return errors.New("could not write to the clipboard")
	}
	return nil
}

// ServiceShutdown cancels the race and deletes its sandboxes, so nothing keeps running after quit.
func (s *ArenaService) ServiceShutdown() error {
	s.mu.Lock()
	race, cancel := s.race, s.cancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if race != nil {
		s.deleteSandboxes(race.Sandboxes())
	}
	return nil
}

func (s *ArenaService) deleteSandboxes(ids []string) {
	if len(ids) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_ = s.fleet.Delete(ctx, ids...)
}

func (s *ArenaService) current() *arena.Race {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.race
}

func (s *ArenaService) requireRace() (*arena.Race, error) {
	if race := s.current(); race != nil {
		return race, nil
	}
	return nil, errors.New("no race yet")
}
