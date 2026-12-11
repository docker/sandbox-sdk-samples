package workbench

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	acp "github.com/coder/acp-go-sdk"
)

// ItemKind is what an item of a transcript shows.
type ItemKind string

const (
	ItemUser       ItemKind = "user"       // a message from the person
	ItemAgent      ItemKind = "agent"      // the agent's reply, streamed
	ItemThought    ItemKind = "thought"    // the agent's reasoning, streamed
	ItemTool       ItemKind = "tool"       // a tool call and its result
	ItemPlan       ItemKind = "plan"       // the agent's plan for the turn
	ItemPermission ItemKind = "permission" // the agent asks before it acts
	ItemNotice     ItemKind = "notice"     // something the agent wants the person to know
	ItemTurn       ItemKind = "turn"       // the end of a turn
)

// Item is one entry of a session's transcript. An item with an ID seen before replaces it.
type Item struct {
	ID         string      `json:"id"`
	Kind       ItemKind    `json:"kind"`
	At         time.Time   `json:"at"`
	Text       string      `json:"text,omitempty"`
	Steer      bool        `json:"steer,omitempty"` // sent while the agent was working
	Severity   string      `json:"severity,omitempty"`
	Tool       *ToolCall   `json:"tool,omitempty"`
	Plan       []PlanEntry `json:"plan,omitempty"`
	Permission *Permission `json:"permission,omitempty"`
	Turn       *Turn       `json:"turn,omitempty"`
}

// ToolCall is a tool the agent called, as its updates accumulated.
type ToolCall struct {
	ID        string        `json:"id"`
	Title     string        `json:"title"`
	Kind      string        `json:"kind"`   // read, edit, delete, move, search, execute, think, fetch, other
	Status    string        `json:"status"` // pending, in_progress, completed, failed
	Locations []string      `json:"locations,omitempty"`
	Input     string        `json:"input,omitempty"`
	Output    string        `json:"output,omitempty"`
	Content   []ToolContent `json:"content,omitempty"`
}

// ToolContent is what a tool call produced: text, or a change to a file.
type ToolContent struct {
	Type    string `json:"type"` // text or diff
	Text    string `json:"text,omitempty"`
	Path    string `json:"path,omitempty"`
	OldText string `json:"oldText,omitempty"`
	NewText string `json:"newText,omitempty"`
	NewFile bool   `json:"newFile,omitempty"`
}

// PlanEntry is one step of the agent's plan.
type PlanEntry struct {
	Content  string `json:"content"`
	Status   string `json:"status"` // pending, in_progress, completed
	Priority string `json:"priority"`
}

// Permission is a question the agent asked before acting, and the answer once given.
type Permission struct {
	ToolCallID string             `json:"toolCallId"`
	Title      string             `json:"title"`
	Input      string             `json:"input,omitempty"`
	Options    []PermissionOption `json:"options"`
	Selected   string             `json:"selected,omitempty"` // the chosen option, empty while it waits
	Cancelled  bool               `json:"cancelled,omitempty"`
}

// PermissionOption is one answer to a permission request.
type PermissionOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"` // allow_once, allow_always, reject_once, reject_always
}

// Turn is how a turn ended.
type Turn struct {
	StopReason string `json:"stopReason,omitempty"`
	Error      string `json:"error,omitempty"`
}

// Size limits of what a transcript keeps of tool calls.
const (
	maxToolText = 16 << 10
	maxDiffText = 256 << 10
)

// Transcript folds a session's ACP updates into items. It is not safe for concurrent use.
type Transcript struct {
	now   func() time.Time
	items []Item
	index map[string]int
	seq   int
	// open is the item that streamed chunks of its kind extend, until another item comes between.
	open string
	// plan is the plan item of the current turn, which later plan updates replace.
	plan string
}

// NewTranscript starts an empty transcript.
func NewTranscript() *Transcript {
	return &Transcript{now: time.Now, index: map[string]int{}}
}

// Items is a copy of every item, in order.
func (t *Transcript) Items() []Item { return append([]Item(nil), t.items...) }

// Reset forgets every item, before a reloaded session replays its history.
func (t *Transcript) Reset() {
	*t = Transcript{now: t.now, index: map[string]int{}}
}

// AddUser records a message from the person.
func (t *Transcript) AddUser(text string, steer bool) Item {
	t.plan = ""
	return t.put(Item{ID: t.nextID("u"), Kind: ItemUser, Text: text, Steer: steer})
}

// AddPermission records a question the agent asked, and returns it to answer later by its ID.
func (t *Transcript) AddPermission(req acp.RequestPermissionRequest) Item {
	p := &Permission{ToolCallID: string(req.ToolCall.ToolCallId)}
	if title, ok := req.ToolCall.Title.Value(); ok {
		p.Title = title
	} else if i, ok := t.index[toolItemID(req.ToolCall.ToolCallId)]; ok && t.items[i].Tool != nil {
		p.Title = t.items[i].Tool.Title
	}
	if raw, ok := req.ToolCall.RawInput.Value(); ok {
		p.Input = clip(prettyJSON(raw), maxToolText)
	}
	for _, o := range req.Options {
		p.Options = append(p.Options, PermissionOption{ID: string(o.OptionId), Name: o.Name, Kind: string(o.Kind)})
	}
	return t.put(Item{ID: t.nextID("p"), Kind: ItemPermission, Permission: p})
}

// ResolvePermission records the answer to a permission request: an option, or none when cancelled.
func (t *Transcript) ResolvePermission(id, optionID string) (Item, bool) {
	i, ok := t.index[id]
	if !ok || t.items[i].Permission == nil {
		return Item{}, false
	}
	p := *t.items[i].Permission
	p.Selected, p.Cancelled = optionID, optionID == ""
	t.items[i].Permission = &p
	return t.items[i], true
}

// EndTurn records how a turn ended.
func (t *Transcript) EndTurn(stopReason string, err error) Item {
	turn := &Turn{StopReason: stopReason}
	if err != nil {
		turn.Error = err.Error()
	}
	t.plan = ""
	return t.put(Item{ID: t.nextID("t"), Kind: ItemTurn, Turn: turn})
}

// AddNotice records a message for the person that no agent update carries, such as a lost connection.
func (t *Transcript) AddNotice(severity, text string) Item {
	return t.put(Item{ID: t.nextID("n"), Kind: ItemNotice, Severity: severity, Text: text})
}

// Apply folds one update in and returns the items it created or changed. Updates about the
// session rather than its conversation (usage, modes, commands, options) change no item.
func (t *Transcript) Apply(u acp.SessionUpdate) []Item {
	switch {
	case u.AgentMessageChunk != nil:
		return t.chunk(ItemAgent, u.AgentMessageChunk.Content)
	case u.AgentThoughtChunk != nil:
		return t.chunk(ItemThought, u.AgentThoughtChunk.Content)
	case u.UserMessageChunk != nil:
		// A reloaded session replays the person's messages this way.
		return t.chunk(ItemUser, u.UserMessageChunk.Content)
	case u.ToolCall != nil:
		return []Item{t.toolCall(u.ToolCall)}
	case u.ToolCallUpdate != nil:
		if item, ok := t.toolCallUpdate(u.ToolCallUpdate); ok {
			return []Item{item}
		}
	case u.Plan != nil:
		return []Item{t.planUpdate(u.Plan.Entries)}
	case u.Notice != nil:
		text := u.Notice.Title
		if u.Notice.Description != nil && *u.Notice.Description != "" {
			text += "\n" + *u.Notice.Description
		}
		return []Item{t.AddNotice(string(u.Notice.Severity), text)}
	}
	return nil
}

// chunk extends the open item of the kind, or starts one.
func (t *Transcript) chunk(kind ItemKind, c acp.ContentBlock) []Item {
	text := contentText(c)
	if text == "" {
		return nil
	}
	if i, ok := t.index[t.open]; ok && t.items[i].Kind == kind {
		t.items[i].Text += text
		return []Item{t.items[i]}
	}
	prefix := map[ItemKind]string{ItemAgent: "a", ItemThought: "r", ItemUser: "u"}[kind]
	if kind == ItemUser {
		t.plan = ""
	}
	item := t.put(Item{ID: t.nextID(prefix), Kind: kind, Text: text})
	t.open = item.ID
	return []Item{item}
}

func (t *Transcript) toolCall(c *acp.SessionUpdateToolCall) Item {
	tool := &ToolCall{
		ID: string(c.ToolCallId), Title: c.Title, Kind: string(c.Kind), Status: string(c.Status),
		Locations: locations(c.Locations), Content: toolContent(c.Content),
	}
	if tool.Status == "" {
		tool.Status = string(acp.ToolCallStatusPending)
	}
	tool.Input = clip(prettyJSON(c.RawInput), maxToolText)
	tool.Output = clip(rawText(c.RawOutput), maxToolText)
	id := toolItemID(c.ToolCallId)
	if i, ok := t.index[id]; ok {
		t.items[i].Tool = tool
		return t.items[i]
	}
	return t.put(Item{ID: id, Kind: ItemTool, Tool: tool})
}

func (t *Transcript) toolCallUpdate(u *acp.SessionToolCallUpdate) (Item, bool) {
	i, ok := t.index[toolItemID(u.ToolCallId)]
	if !ok {
		// An update for a call never announced: show what it says.
		item := t.toolCall(&acp.SessionUpdateToolCall{ToolCallId: u.ToolCallId})
		i = t.index[item.ID]
	}
	tool := *t.items[i].Tool
	if v, ok := u.Title.Value(); ok && v != "" {
		tool.Title = v
	}
	if v, ok := u.Kind.Value(); ok && v != "" {
		tool.Kind = string(v)
	}
	if v, ok := u.Status.Value(); ok && v != "" {
		tool.Status = string(v)
	}
	if v, ok := u.Locations.Value(); ok && len(v) > 0 {
		tool.Locations = locations(v)
	}
	if v, ok := u.Content.Value(); ok && len(v) > 0 {
		tool.Content = toolContent(v)
	}
	if v, ok := u.RawInput.Value(); ok && len(v) > 0 && string(v) != "{}" {
		tool.Input = clip(prettyJSON(v), maxToolText)
	}
	if v, ok := u.RawOutput.Value(); ok && len(v) > 0 {
		tool.Output = clip(rawText(v), maxToolText)
	}
	t.items[i].Tool = &tool
	return t.items[i], true
}

// planUpdate replaces the plan of the current turn: each update carries the whole plan.
func (t *Transcript) planUpdate(entries []acp.PlanEntry) Item {
	plan := make([]PlanEntry, 0, len(entries))
	for _, e := range entries {
		plan = append(plan, PlanEntry{Content: e.Content, Status: string(e.Status), Priority: string(e.Priority)})
	}
	if i, ok := t.index[t.plan]; ok {
		t.items[i].Plan = plan
		return t.items[i]
	}
	item := t.put(Item{ID: t.nextID("plan"), Kind: ItemPlan, Plan: plan})
	t.plan = item.ID
	return item
}

// put appends an item; any other item closes the open stream.
func (t *Transcript) put(item Item) Item {
	if item.At.IsZero() {
		item.At = t.now()
	}
	t.index[item.ID] = len(t.items)
	t.items = append(t.items, item)
	t.open = ""
	return item
}

func (t *Transcript) nextID(prefix string) string {
	t.seq++
	return fmt.Sprintf("%s%d", prefix, t.seq)
}

func toolItemID(id acp.ToolCallId) string { return "tool:" + string(id) }

func contentText(c acp.ContentBlock) string {
	switch {
	case c.Text != nil:
		return c.Text.Text
	case c.ResourceLink != nil:
		return c.ResourceLink.Uri
	}
	return ""
}

func locations(ls []acp.ToolCallLocation) []string {
	var out []string
	for _, l := range ls {
		if l.Line != nil {
			out = append(out, fmt.Sprintf("%s:%d", l.Path, *l.Line))
			continue
		}
		out = append(out, l.Path)
	}
	return out
}

func toolContent(cs []acp.ToolCallContent) []ToolContent {
	var out []ToolContent
	for _, c := range cs {
		switch {
		case c.Diff != nil:
			d := ToolContent{Type: "diff", Path: c.Diff.Path, NewText: clip(c.Diff.NewText, maxDiffText), NewFile: c.Diff.OldText == nil}
			if c.Diff.OldText != nil {
				d.OldText = clip(*c.Diff.OldText, maxDiffText)
			}
			out = append(out, d)
		case c.Content != nil:
			if text := contentText(c.Content.Content); text != "" {
				out = append(out, ToolContent{Type: "text", Text: clip(text, maxToolText)})
			}
		}
	}
	return out
}

// rawText shows a tool's raw output: a JSON string as its text, anything else as compact JSON.
func rawText(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var obj struct {
		Content string `json:"content"`
		Output  string `json:"output"`
	}
	if json.Unmarshal(raw, &obj) == nil && (obj.Content != "" || obj.Output != "") {
		return obj.Content + obj.Output
	}
	return prettyJSON(raw)
}

func prettyJSON(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" || string(raw) == "{}" {
		return ""
	}
	var b strings.Builder
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return string(raw)
	}
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
	return strings.TrimSpace(b.String())
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && s[n]&0xC0 == 0x80 {
		n--
	}
	return s[:n] + "\n…"
}
