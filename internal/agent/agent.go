// Package agent is a tool-use loop between Claude and a sandbox: the model
// decides, the toolbox runs what it asks for in the sandbox, until the model
// stops asking. It renders nothing: it reports what happens as Events, and
// each frontend (a terminal, a desktop app) shows them its own way.
package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync"

	"github.com/anthropics/anthropic-sdk-go"
	sandbox "github.com/docker/sandbox-sdk/go"

	"github.com/docker/sandbox-sdk-samples/internal/toolbox"
)

// DefaultModel is the model used when none is given.
const DefaultModel = anthropic.ModelClaudeSonnet4_6

const systemPrompt = `You are a software engineer working in an isolated Linux sandbox (a microVM) that belongs to you alone.
You can run any command, install packages (pip, apt with sudo) and break things: the sandbox is disposable.
The workspace is /home/agent/workspace. Work step by step, verify your work by running it, and finish with a short summary of what you did.`

type EventKind string

const (
	EventText       EventKind = "text"        // the model said something
	EventToolCall   EventKind = "tool_call"   // the model asked for a tool
	EventToolResult EventKind = "tool_result" // the tool ran; IsError when it failed
)

type Event struct {
	Kind    EventKind `json:"kind"`
	Text    string    `json:"text,omitempty"`
	ToolID  string    `json:"tool_id,omitempty"`
	Tool    string    `json:"tool,omitempty"`
	Summary string    `json:"summary,omitempty"` // one line describing a tool call's input
	Input   string    `json:"input,omitempty"`   // the tool call's input as JSON
	IsError bool      `json:"is_error,omitempty"`
}

// Sink receives the events of a conversation, in order, from the goroutine
// that called Ask.
type Sink func(Event)

type Options struct {
	Model    anthropic.Model // DefaultModel when empty
	MaxTurns int             // model calls per Ask; 40 when zero
}

// Agent holds one conversation with one sandbox. Ask calls are serialized.
type Agent struct {
	llm      anthropic.Client
	model    anthropic.Model
	maxTurns int
	tools    map[string]tool

	mu      sync.Mutex
	history []anthropic.MessageParam
}

func New(llm anthropic.Client, tb toolbox.Toolbox, box *sandbox.Sandbox, opts Options) *Agent {
	if opts.Model == "" {
		opts.Model = DefaultModel
	}
	if opts.MaxTurns == 0 {
		opts.MaxTurns = 40
	}
	return &Agent{llm: llm, model: opts.Model, maxTurns: opts.MaxTurns, tools: tools(tb, box)}
}

// Ask continues the conversation with prompt and runs tools until the model
// answers without asking for one.
func (a *Agent) Ask(ctx context.Context, prompt string, sink Sink) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.history = append(a.history, anthropic.NewUserMessage(anthropic.NewTextBlock(prompt)))
	for turn := 0; turn < a.maxTurns; turn++ {
		msg, err := a.llm.Messages.New(ctx, anthropic.MessageNewParams{
			Model:     a.model,
			MaxTokens: 8192,
			System:    []anthropic.TextBlockParam{{Text: systemPrompt}},
			Messages:  a.history,
			Tools:     a.toolParams(),
		})
		if err != nil {
			a.dropUnanswered()
			return err
		}
		a.history = append(a.history, msg.ToParam())

		var results []anthropic.ContentBlockParamUnion
		for _, block := range msg.Content {
			switch b := block.AsAny().(type) {
			case anthropic.TextBlock:
				sink(Event{Kind: EventText, Text: b.Text})
			case anthropic.ToolUseBlock:
				results = append(results, a.runTool(ctx, b, sink))
			}
		}
		if len(results) == 0 {
			return nil
		}
		a.history = append(a.history, anthropic.NewUserMessage(results...))
	}
	return fmt.Errorf("stopped after %d turns", a.maxTurns)
}

// dropUnanswered removes a trailing user message the model never answered,
// so the conversation stays valid for the next Ask after a failed call.
func (a *Agent) dropUnanswered() {
	if n := len(a.history); n > 0 && a.history[n-1].Role == anthropic.MessageParamRoleUser {
		a.history = a.history[:n-1]
	}
}

func (a *Agent) runTool(ctx context.Context, use anthropic.ToolUseBlock, sink Sink) anthropic.ContentBlockParamUnion {
	sink(Event{Kind: EventToolCall, ToolID: use.ID, Tool: use.Name, Summary: Summary(use.Input), Input: string(use.Input)})
	t, ok := a.tools[use.Name]
	if !ok {
		msg := "unknown tool " + use.Name
		sink(Event{Kind: EventToolResult, ToolID: use.ID, Tool: use.Name, Text: msg, IsError: true})
		return anthropic.NewToolResultBlock(use.ID, msg, true)
	}
	out, err := t.call(ctx, use.Input)
	if err != nil {
		out = err.Error()
	}
	sink(Event{Kind: EventToolResult, ToolID: use.ID, Tool: use.Name, Text: out, IsError: err != nil})
	return anthropic.NewToolResultBlock(use.ID, out, err != nil)
}

func (a *Agent) toolParams() []anthropic.ToolUnionParam {
	names := make([]string, 0, len(a.tools))
	for name := range a.tools {
		names = append(names, name)
	}
	slices.Sort(names) // a stable tool list keeps the prompt cacheable
	params := make([]anthropic.ToolUnionParam, 0, len(names))
	for _, name := range names {
		def := a.tools[name].def
		params = append(params, anthropic.ToolUnionParam{OfTool: &def})
	}
	return params
}

// Summary describes a tool input on one line: the command for bash, the
// path for files.
func Summary(raw json.RawMessage) string {
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return string(raw)
	}
	for _, key := range []string{"command", "path"} {
		if v, ok := m[key].(string); ok {
			return v
		}
	}
	return string(raw)
}
