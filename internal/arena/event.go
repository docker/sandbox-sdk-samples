package arena

import "time"

// EventKind classifies what an agent did, independent of which agent CLI reported it.
type EventKind string

const (
	EventMessage  EventKind = "message"  // the agent said something
	EventThinking EventKind = "thinking" // the agent reasoned out loud
	EventTool     EventKind = "tool"     // the agent called a tool (edit, read, search, ...)
	EventCommand  EventKind = "command"  // the agent ran a shell command
	EventFile     EventKind = "file"     // the agent changed files
	EventPlan     EventKind = "plan"     // the agent updated its todo list
	EventResult   EventKind = "result"   // the agent finished its turn
	EventError    EventKind = "error"    // the agent reported a failure
	EventSystem   EventKind = "system"   // the agent CLI started or changed state
)

// EventStatus is the state of an event that can be in progress, such as a tool call.
type EventStatus string

const (
	StatusRunning EventStatus = "running"
	StatusOK      EventStatus = "ok"
	StatusFailed  EventStatus = "failed"
)

// Event is one step of an agent's work. Events with the same ID describe the same step:
// a later one replaces the earlier, as when a tool call completes.
type Event struct {
	ID      string      `json:"id"`
	Kind    EventKind   `json:"kind"`
	Title   string      `json:"title"`
	Detail  string      `json:"detail,omitempty"`
	Output  string      `json:"output,omitempty"`
	Status  EventStatus `json:"status,omitempty"`
	Usage   *Usage      `json:"usage,omitempty"`
	Files   []string    `json:"files,omitempty"`
	At      time.Time   `json:"at"`
	updates bool        // the event completes an earlier one with the same ID
}

// Usage is the token and cost accounting an agent reports.
type Usage struct {
	InputTokens  int64   `json:"inputTokens"`
	OutputTokens int64   `json:"outputTokens"`
	CachedTokens int64   `json:"cachedTokens"`
	CostUSD      float64 `json:"costUSD"`
}

// Stats summarise a lane's events.
type Stats struct {
	Messages     int      `json:"messages"`
	ToolCalls    int      `json:"toolCalls"`
	Commands     int      `json:"commands"`
	FailedSteps  int      `json:"failedSteps"`
	FilesTouched []string `json:"filesTouched"`
	Usage        Usage    `json:"usage"`
}

// Apply folds one event into the stats. Updates of an earlier event count only their outcome.
func (s *Stats) Apply(e Event) {
	if e.Status == StatusFailed {
		s.FailedSteps++
	}
	for _, f := range e.Files {
		s.touch(f)
	}
	if e.Usage != nil {
		s.Usage.InputTokens += e.Usage.InputTokens
		s.Usage.OutputTokens += e.Usage.OutputTokens
		s.Usage.CachedTokens += e.Usage.CachedTokens
		s.Usage.CostUSD += e.Usage.CostUSD
	}
	if e.updates {
		return
	}
	switch e.Kind {
	case EventMessage:
		s.Messages++
	case EventTool, EventFile:
		s.ToolCalls++
	case EventCommand:
		s.Commands++
	}
}

func (s *Stats) touch(path string) {
	for _, f := range s.FilesTouched {
		if f == path {
			return
		}
	}
	s.FilesTouched = append(s.FilesTouched, path)
}

// Parser turns the JSON lines an agent CLI prints into events.
type Parser interface {
	// Feed parses one line of the agent's standard output. Lines that are not events yield nothing.
	Feed(line []byte) []Event
	// Summary is the agent's final answer, once it gave one.
	Summary() string
}
