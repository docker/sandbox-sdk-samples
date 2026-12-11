package arena

import (
	"encoding/json"
	"fmt"
	"path"
	"strings"
	"time"
)

// claudeParser reads the stream-json output of `claude -p --output-format stream-json --verbose`.
type claudeParser struct {
	now     func() time.Time
	tools   map[string]claudeToolUse // tool_use id → the call, to title its result
	summary string
	seq     int
}

type claudeToolUse struct {
	name   string
	kind   EventKind
	title  string
	detail string // shown instead of the raw input when set
	files  []string
}

func newClaudeParser() Parser {
	return &claudeParser{now: time.Now, tools: map[string]claudeToolUse{}}
}

type claudeLine struct {
	Type    string `json:"type"`
	Subtype string `json:"subtype"`
	Model   string `json:"model"`
	Message struct {
		Content []claudeContent `json:"content"`
	} `json:"message"`
	// result lines
	IsError      bool    `json:"is_error"`
	Result       string  `json:"result"`
	NumTurns     int     `json:"num_turns"`
	DurationMS   int64   `json:"duration_ms"`
	TotalCostUSD float64 `json:"total_cost_usd"`
	Usage        struct {
		InputTokens              int64 `json:"input_tokens"`
		OutputTokens             int64 `json:"output_tokens"`
		CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
		CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
	} `json:"usage"`
}

type claudeContent struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Thinking  string          `json:"thinking"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	IsError   bool            `json:"is_error"`
}

func (p *claudeParser) Summary() string { return p.summary }

func (p *claudeParser) Feed(line []byte) []Event {
	var l claudeLine
	if json.Unmarshal(line, &l) != nil {
		return nil
	}
	switch l.Type {
	case "system":
		if l.Subtype == "init" && l.Model != "" {
			return []Event{p.event(EventSystem, "Session started", "model "+l.Model)}
		}
	case "assistant":
		return p.assistant(l.Message.Content)
	case "user":
		return p.toolResults(l.Message.Content)
	case "result":
		return []Event{p.result(l)}
	}
	return nil
}

func (p *claudeParser) assistant(content []claudeContent) []Event {
	var events []Event
	for _, c := range content {
		switch c.Type {
		case "text":
			if text := strings.TrimSpace(c.Text); text != "" {
				events = append(events, p.event(EventMessage, firstLine(text), text))
			}
		case "thinking":
			if text := strings.TrimSpace(c.Thinking); text != "" {
				events = append(events, p.event(EventThinking, firstLine(text), text))
			}
		case "tool_use":
			use := describeClaudeTool(c.Name, c.Input)
			p.tools[c.ID] = use
			detail := use.detail
			if detail == "" {
				detail = compactJSON(c.Input)
			}
			e := Event{ID: c.ID, Kind: use.kind, Title: clip(use.title, 160), Detail: clip(detail, 8000), Status: StatusRunning, Files: use.files, At: p.now()}
			if use.kind == EventPlan {
				e.Status = StatusOK
			}
			events = append(events, e)
		}
	}
	return events
}

func (p *claudeParser) toolResults(content []claudeContent) []Event {
	var events []Event
	for _, c := range content {
		if c.Type != "tool_result" {
			continue
		}
		use, ok := p.tools[c.ToolUseID]
		if !ok {
			continue
		}
		status := StatusOK
		if c.IsError {
			status = StatusFailed
		}
		events = append(events, Event{
			ID: c.ToolUseID, Kind: use.kind, Title: use.title, Output: clip(toolResultText(c.Content), 4000),
			Status: status, At: p.now(), updates: true,
		})
	}
	return events
}

func (p *claudeParser) result(l claudeLine) Event {
	p.summary = strings.TrimSpace(l.Result)
	e := p.event(EventResult, fmt.Sprintf("Finished in %d turns", l.NumTurns), p.summary)
	e.Status = StatusOK
	if l.IsError || l.Subtype != "success" {
		e.Kind, e.Status, e.Title = EventError, StatusFailed, "Stopped: "+l.Subtype
	}
	e.Usage = &Usage{
		InputTokens:  l.Usage.InputTokens + l.Usage.CacheCreationInputTokens,
		OutputTokens: l.Usage.OutputTokens,
		CachedTokens: l.Usage.CacheReadInputTokens,
		CostUSD:      l.TotalCostUSD,
	}
	return e
}

func (p *claudeParser) event(kind EventKind, title, detail string) Event {
	p.seq++
	return Event{ID: fmt.Sprintf("c%d", p.seq), Kind: kind, Title: clip(title, 160), Detail: clip(detail, 8000), At: p.now()}
}

// describeClaudeTool names a Claude Code tool call the way a person would read it.
func describeClaudeTool(name string, raw json.RawMessage) claudeToolUse {
	var in struct {
		Command     string `json:"command"`
		Description string `json:"description"`
		FilePath    string `json:"file_path"`
		Path        string `json:"path"`
		Pattern     string `json:"pattern"`
		URL         string `json:"url"`
		Query       string `json:"query"`
		Prompt      string `json:"prompt"`
		Todos       []struct {
			Content string `json:"content"`
			Status  string `json:"status"`
		} `json:"todos"`
	}
	_ = json.Unmarshal(raw, &in)
	switch name {
	case "Bash":
		return claudeToolUse{name: name, kind: EventCommand, title: "$ " + firstLine(in.Command)}
	case "Write":
		return claudeToolUse{name: name, kind: EventFile, title: "Write " + path.Base(in.FilePath), files: []string{in.FilePath}}
	case "Edit", "MultiEdit", "NotebookEdit":
		return claudeToolUse{name: name, kind: EventFile, title: "Edit " + path.Base(in.FilePath), files: []string{in.FilePath}}
	case "Read":
		return claudeToolUse{name: name, kind: EventTool, title: "Read " + path.Base(in.FilePath)}
	case "Grep", "Glob":
		return claudeToolUse{name: name, kind: EventTool, title: name + " " + in.Pattern}
	case "WebFetch":
		return claudeToolUse{name: name, kind: EventTool, title: "Fetch " + in.URL}
	case "WebSearch":
		return claudeToolUse{name: name, kind: EventTool, title: "Search " + in.Query}
	case "TodoWrite":
		var items []string
		for _, t := range in.Todos {
			items = append(items, todoMark(t.Status)+" "+t.Content)
		}
		return claudeToolUse{name: name, kind: EventPlan, title: fmt.Sprintf("Plan (%d steps)", len(in.Todos)), detail: strings.Join(items, "\n")}
	case "Task":
		return claudeToolUse{name: name, kind: EventTool, title: "Subagent: " + firstLine(in.Description)}
	}
	return claudeToolUse{name: name, kind: EventTool, title: name}
}

func todoMark(status string) string {
	switch status {
	case "completed":
		return "✓"
	case "in_progress":
		return "▸"
	}
	return "○"
}

// toolResultText reads a tool_result content, which is either a string or a list of text blocks.
func toolResultText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) == nil {
		var b strings.Builder
		for _, block := range blocks {
			b.WriteString(block.Text)
		}
		return b.String()
	}
	return ""
}
