// Package services binds the arena to the Wails frontend: each service is a thin adapter that
// forwards calls to package arena and turns its callbacks into frontend events.
package services

import (
	"github.com/docker/sandbox-sdk-samples/internal/arena"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// Events the frontend listens to.
const (
	EventRace         = "arena:race"
	EventLane         = "arena:lane"
	EventLaneEvent    = "arena:event"
	EventJudge        = "arena:judge"
	EventTerminalData = "terminal:data"
	EventTerminalExit = "terminal:exit"
)

// LaneEventPayload is one agent event of one lane.
type LaneEventPayload struct {
	LaneID string      `json:"laneId"`
	Event  arena.Event `json:"event"`
}

// TerminalData is output of a terminal, base64 encoded since it is raw terminal bytes.
type TerminalData struct {
	ID   string `json:"id"`
	Data string `json:"data"`
}

// TerminalExit says a terminal's shell ended.
type TerminalExit struct {
	ID       string `json:"id"`
	ExitCode int    `json:"exitCode"`
	Error    string `json:"error"`
}

func init() {
	application.RegisterEvent[arena.RaceView](EventRace)
	application.RegisterEvent[arena.LaneView](EventLane)
	application.RegisterEvent[LaneEventPayload](EventLaneEvent)
	application.RegisterEvent[string](EventJudge)
	application.RegisterEvent[TerminalData](EventTerminalData)
	application.RegisterEvent[TerminalExit](EventTerminalExit)
}

// emit sends an event to every window once the app runs.
func emit(name string, data any) {
	if app := application.Get(); app != nil {
		app.Event.Emit(name, data)
	}
}

// raceEvents forwards a race's changes to the frontend.
type raceEvents struct{}

func (raceEvents) RaceChanged(v arena.RaceView) { emit(EventRace, v) }
func (raceEvents) LaneChanged(v arena.LaneView) { emit(EventLane, v) }
func (raceEvents) LaneEvent(laneID string, e arena.Event) {
	emit(EventLaneEvent, LaneEventPayload{LaneID: laneID, Event: e})
}
func (raceEvents) JudgeText(delta string) { emit(EventJudge, delta) }
