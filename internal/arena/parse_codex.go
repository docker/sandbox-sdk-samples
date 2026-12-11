package arena

import (
	"encoding/json"
	"fmt"
	"path"
	"strings"
	"time"
)

// codexParser reads the JSON lines of `codex exec --json`.
type codexParser struct {
	now     func() time.Time
	seen    map[string]bool // item ids already reported, whose later forms update them
	summary string
	seq     int
}

func newCodexParser() Parser { return &codexParser{now: time.Now, seen: map[string]bool{}} }

type codexLine struct {
	Type  string    `json:"type"`
	Item  codexItem `json:"item"`
	Usage struct {
		InputTokens       int64 `json:"input_tokens"`
		CachedInputTokens int64 `json:"cached_input_tokens"`
		OutputTokens      int64 `json:"output_tokens"`
	} `json:"usage"`
	Error   *struct{ Message string } `json:"error"`
	Message string                    `json:"message"`
}

type codexItem struct {
	ID               string `json:"id"`
	Type             string `json:"type"`
	Text             string `json:"text"`
	Command          string `json:"command"`
	AggregatedOutput string `json:"aggregated_output"`
	ExitCode         *int   `json:"exit_code"`
	Status           string `json:"status"`
	Changes          []struct {
		Path string `json:"path"`
		Kind string `json:"kind"`
	} `json:"changes"`
	Server string `json:"server"`
	Tool   string `json:"tool"`
	Query  string `json:"query"`
	Items  []struct {
		Text      string `json:"text"`
		Completed bool   `json:"completed"`
	} `json:"items"`
}

func (p *codexParser) Summary() string { return p.summary }

func (p *codexParser) Feed(line []byte) []Event {
	var l codexLine
	if json.Unmarshal(line, &l) != nil {
		return nil
	}
	switch l.Type {
	case "thread.started":
		return []Event{p.event(EventSystem, "Session started", "")}
	case "item.started", "item.updated", "item.completed":
		if e, ok := p.item(l.Item, l.Type); ok {
			return []Event{e}
		}
	case "turn.completed":
		e := p.event(EventResult, "Turn complete", p.summary)
		e.Status = StatusOK
		e.Usage = &Usage{
			InputTokens:  l.Usage.InputTokens - l.Usage.CachedInputTokens,
			OutputTokens: l.Usage.OutputTokens,
			CachedTokens: l.Usage.CachedInputTokens,
		}
		return []Event{e}
	case "turn.failed":
		msg := "turn failed"
		if l.Error != nil {
			msg = l.Error.Message
		}
		e := p.event(EventError, "Turn failed", msg)
		e.Status = StatusFailed
		return []Event{e}
	case "error":
		e := p.event(EventError, "Error", l.Message)
		e.Status = StatusFailed
		return []Event{e}
	}
	return nil
}

// item maps one codex thread item; its started, updated and completed forms share the item id,
// and some items are only ever reported completed.
func (p *codexParser) item(it codexItem, phase string) (e Event, ok bool) {
	completed := phase == "item.completed"
	e = Event{ID: "x" + it.ID, At: p.now(), Status: StatusRunning, updates: p.seen[it.ID]}
	defer func() {
		if ok {
			p.seen[it.ID] = true
		}
	}()
	if completed {
		e.Status = StatusOK
	}
	switch it.Type {
	case "agent_message":
		text := strings.TrimSpace(it.Text)
		if text == "" || !completed {
			return Event{}, false
		}
		p.summary = text
		e.Kind, e.Title, e.Detail, e.updates = EventMessage, clip(firstLine(text), 160), clip(text, 8000), false
	case "reasoning":
		text := strings.TrimSpace(it.Text)
		if text == "" || !completed {
			return Event{}, false
		}
		e.Kind, e.Title, e.Detail, e.updates = EventThinking, clip(firstLine(strings.Trim(text, "* ")), 160), clip(text, 8000), false
	case "command_execution":
		e.Kind, e.Title, e.Detail = EventCommand, clip("$ "+firstLine(unwrapShell(it.Command)), 160), it.Command
		e.Output = clip(it.AggregatedOutput, 4000)
		if completed && (it.Status == "failed" || (it.ExitCode != nil && *it.ExitCode != 0)) {
			e.Status = StatusFailed
		}
	case "file_change":
		e.Kind = EventFile
		var names []string
		for _, c := range it.Changes {
			e.Files = append(e.Files, c.Path)
			names = append(names, c.Kind+" "+path.Base(c.Path))
		}
		e.Title = clip(strings.Join(names, ", "), 160)
		if e.Title == "" {
			e.Title = "File change"
		}
		if it.Status == "failed" {
			e.Status = StatusFailed
		}
	case "mcp_tool_call":
		e.Kind, e.Title = EventTool, it.Server+"."+it.Tool
	case "web_search":
		e.Kind, e.Title = EventTool, "Search "+it.Query
	case "todo_list":
		var lines []string
		done := 0
		for _, t := range it.Items {
			mark := "○"
			if t.Completed {
				mark = "✓"
				done++
			}
			lines = append(lines, mark+" "+t.Text)
		}
		e.Kind, e.Title, e.Detail, e.Status, e.updates = EventPlan, fmt.Sprintf("Plan (%d/%d done)", done, len(it.Items)), strings.Join(lines, "\n"), StatusOK, false
	case "error":
		e.Kind, e.Title, e.Detail, e.Status, e.updates = EventError, "Error", it.Text, StatusFailed, false
	default:
		return Event{}, false
	}
	return e, true
}

func (p *codexParser) event(kind EventKind, title, detail string) Event {
	p.seq++
	return Event{ID: fmt.Sprintf("x-%d", p.seq), Kind: kind, Title: clip(title, 160), Detail: clip(detail, 8000), At: p.now()}
}

// unwrapShell strips the `/bin/sh -lc "..."` wrapper codex puts around commands.
func unwrapShell(cmd string) string {
	for _, prefix := range []string{"/bin/bash -lc ", "/bin/sh -lc ", "bash -lc ", "sh -lc "} {
		if rest, ok := strings.CutPrefix(cmd, prefix); ok {
			if len(rest) >= 2 && (rest[0] == '"' || rest[0] == '\'') && rest[len(rest)-1] == rest[0] {
				rest = rest[1 : len(rest)-1]
			}
			return strings.ReplaceAll(rest, `\"`, `"`)
		}
	}
	return cmd
}
