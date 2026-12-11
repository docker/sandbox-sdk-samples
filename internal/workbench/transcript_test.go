package workbench

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	acp "github.com/coder/acp-go-sdk"
)

// apply folds JSON session notifications, as the adapters sent them, into t.
func apply(t *testing.T, tr *Transcript, lines ...string) []Item {
	t.Helper()
	var changed []Item
	for _, l := range lines {
		var n acp.SessionNotification
		if err := json.Unmarshal([]byte(l), &n); err != nil {
			t.Fatalf("decode %s: %v", l, err)
		}
		changed = append(changed, tr.Apply(n.Update)...)
	}
	return changed
}

func TestChunksStreamIntoOneItemUntilSomethingElseComes(t *testing.T) {
	tr := NewTranscript()
	apply(t, tr,
		`{"sessionId":"s","update":{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"Thinking "}}}`,
		`{"sessionId":"s","update":{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"hard."}}}`,
		`{"sessionId":"s","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Hello"}}}`,
		`{"sessionId":"s","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":" world"}}}`,
		`{"sessionId":"s","update":{"sessionUpdate":"tool_call","toolCallId":"t1","title":"ls","kind":"execute","status":"pending"}}`,
		`{"sessionId":"s","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Done."}}}`,
	)
	items := tr.Items()
	if len(items) != 4 {
		t.Fatalf("items = %+v", items)
	}
	if items[0].Kind != ItemThought || items[0].Text != "Thinking hard." {
		t.Errorf("thought = %+v", items[0])
	}
	if items[1].Kind != ItemAgent || items[1].Text != "Hello world" {
		t.Errorf("message = %+v", items[1])
	}
	if items[3].Kind != ItemAgent || items[3].Text != "Done." {
		t.Errorf("a message after a tool call is a new item: %+v", items[3])
	}
}

// Claude Code's adapter announces a call empty, then fills it in, then reports a structured diff.
func TestClaudeToolCallAccumulates(t *testing.T) {
	tr := NewTranscript()
	changed := apply(t, tr,
		`{"sessionId":"s","update":{"_meta":{"claudeCode":{"toolName":"Edit"}},"kind":"edit","name":"Edit","rawInput":{},"sessionUpdate":"tool_call","status":"pending","title":"Edit","toolCallId":"toolu_1"}}`,
		`{"sessionId":"s","update":{"_meta":{"claudeCode":{"toolName":"Edit"}},"locations":[{"path":"/home/agent/workspace/hello.py"}],"rawInput":{"file_path":"/home/agent/workspace/hello.py"},"sessionUpdate":"tool_call_update","title":"Edit hello.py","toolCallId":"toolu_1"}}`,
		`{"sessionId":"s","update":{"content":[{"newText":"print(\"hello\")","oldText":"print(\"hi\")","path":"/home/agent/workspace/hello.py","type":"diff"}],"sessionUpdate":"tool_call_update","toolCallId":"toolu_1"}}`,
		`{"sessionId":"s","update":{"locations":[{"line":1,"path":"/home/agent/workspace/hello.py"}],"sessionUpdate":"tool_call_update","toolCallId":"toolu_1"}}`,
		`{"sessionId":"s","update":{"rawOutput":"The file has been updated successfully.","sessionUpdate":"tool_call_update","status":"completed","toolCallId":"toolu_1"}}`,
	)
	if len(changed) != 5 || len(tr.Items()) != 1 {
		t.Fatalf("changed %d, items %+v", len(changed), tr.Items())
	}
	tool := tr.Items()[0].Tool
	if tool.Title != "Edit hello.py" || tool.Kind != "edit" || tool.Status != "completed" {
		t.Errorf("tool = %+v", tool)
	}
	if len(tool.Content) != 1 || tool.Content[0].Type != "diff" || tool.Content[0].OldText != `print("hi")` || tool.Content[0].NewFile {
		t.Errorf("content = %+v", tool.Content)
	}
	if len(tool.Locations) != 1 || tool.Locations[0] != "/home/agent/workspace/hello.py:1" {
		t.Errorf("locations = %v", tool.Locations)
	}
	if tool.Output != "The file has been updated successfully." || !strings.Contains(tool.Input, "file_path") {
		t.Errorf("output %q input %q", tool.Output, tool.Input)
	}
}

// Codex reports a new file as a diff without old text.
func TestCodexNewFileDiff(t *testing.T) {
	tr := NewTranscript()
	apply(t, tr, `{"sessionId":"s","update":{"content":[{"_meta":{"kind":"add"},"newText":"print(\"hi\")\n","path":"/w/hello.py","type":"diff"}],"kind":"edit","sessionUpdate":"tool_call","status":"in_progress","title":"Editing files","toolCallId":"exec-1"}}`,
		`{"sessionId":"s","update":{"sessionUpdate":"tool_call_update","status":"completed","toolCallId":"exec-1"}}`)
	tool := tr.Items()[0].Tool
	if !tool.Content[0].NewFile || tool.Status != "completed" || len(tool.Content) != 1 {
		t.Fatalf("tool = %+v", tool)
	}
}

// Docker Agent returns its tool output as text content and as an object.
func TestDockerAgentToolOutput(t *testing.T) {
	tr := NewTranscript()
	apply(t, tr,
		`{"sessionId":"s","update":{"kind":"read","locations":[{"path":"/w/hello.py"}],"name":"read_file","rawInput":{"path":"/w/hello.py"},"sessionUpdate":"tool_call","status":"in_progress","title":"Read: /w/hello.py","toolCallId":"r1"}}`,
		`{"sessionId":"s","update":{"content":[{"content":{"text":"print(\"hello\")\n","type":"text"},"type":"content"}],"name":"read_file","rawOutput":{"content":"print(\"hello\")\n"},"sessionUpdate":"tool_call_update","status":"completed","toolCallId":"r1"}}`)
	tool := tr.Items()[0].Tool
	if tool.Output != "print(\"hello\")\n" || tool.Content[0].Text != "print(\"hello\")\n" {
		t.Fatalf("tool = %+v", tool)
	}
}

func TestPlanUpdatesReplaceThePlanOfTheTurn(t *testing.T) {
	tr := NewTranscript()
	plan := func(status string) string {
		return `{"sessionId":"s","update":{"sessionUpdate":"plan","entries":[{"content":"Write tests","priority":"high","status":"` + status + `"}]}}`
	}
	apply(t, tr, plan("pending"), plan("in_progress"))
	if n := len(tr.Items()); n != 1 || tr.Items()[0].Plan[0].Status != "in_progress" {
		t.Fatalf("items = %+v", tr.Items())
	}
	tr.EndTurn("end_turn", nil)
	tr.AddUser("next", false)
	apply(t, tr, plan("pending"))
	if n := len(tr.Items()); n != 4 {
		t.Fatalf("a new turn starts a new plan: %+v", tr.Items())
	}
}

func TestUserChunksReplayHistory(t *testing.T) {
	tr := NewTranscript()
	apply(t, tr,
		`{"sessionId":"s","update":{"sessionUpdate":"user_message_chunk","content":{"type":"text","text":"Fix the bug"}}}`,
		`{"sessionId":"s","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Fixed."}}}`)
	items := tr.Items()
	if len(items) != 2 || items[0].Kind != ItemUser || items[0].Text != "Fix the bug" {
		t.Fatalf("items = %+v", items)
	}
}

func TestPermissionLifecycle(t *testing.T) {
	tr := NewTranscript()
	apply(t, tr, `{"sessionId":"s","update":{"sessionUpdate":"tool_call","toolCallId":"w1","title":"Write: /w/a.py","kind":"edit","status":"pending"}}`)
	var req acp.RequestPermissionRequest
	if err := json.Unmarshal([]byte(`{"sessionId":"s","toolCall":{"toolCallId":"w1"},"options":[{"optionId":"allow","name":"Allow this action","kind":"allow_once"},{"optionId":"reject","name":"Skip this action","kind":"reject_once"}]}`), &req); err != nil {
		t.Fatal(err)
	}
	item := tr.AddPermission(req)
	if item.Permission.Title != "Write: /w/a.py" || len(item.Permission.Options) != 2 || item.Permission.Selected != "" {
		t.Fatalf("permission = %+v", item.Permission)
	}
	resolved, ok := tr.ResolvePermission(item.ID, "allow")
	if !ok || resolved.Permission.Selected != "allow" || resolved.Permission.Cancelled {
		t.Fatalf("resolved = %+v", resolved.Permission)
	}
	cancelled, _ := tr.ResolvePermission(item.ID, "")
	if !cancelled.Permission.Cancelled {
		t.Fatalf("cancelled = %+v", cancelled.Permission)
	}
	if _, ok := tr.ResolvePermission("nope", "allow"); ok {
		t.Fatal("resolved an unknown permission")
	}
}

func TestEndTurnAndReset(t *testing.T) {
	tr := NewTranscript()
	tr.AddUser("hi", true)
	end := tr.EndTurn("", errors.New("connection lost"))
	if end.Turn.Error != "connection lost" || !tr.Items()[0].Steer {
		t.Fatalf("items = %+v", tr.Items())
	}
	tr.Reset()
	if len(tr.Items()) != 0 {
		t.Fatal("reset kept items")
	}
	if again := tr.AddUser("x", false); again.ID != "u1" {
		t.Fatalf("ids restart after a reset: %s", again.ID)
	}
}

func TestSessionLevelUpdatesChangeNoItem(t *testing.T) {
	tr := NewTranscript()
	if got := apply(t, tr,
		`{"sessionId":"s","update":{"cost":{"amount":0.002,"currency":"USD"},"sessionUpdate":"usage_update","size":1050000,"used":1034}}`,
		`{"sessionId":"s","update":{"sessionUpdate":"current_mode_update","currentModeId":"plan"}}`,
	); len(got) != 0 {
		t.Fatalf("changed = %+v", got)
	}
}

func TestClipKeepsRunes(t *testing.T) {
	if got := clip("héllo", 2); got != "h\n…" {
		t.Fatalf("clip = %q", got)
	}
}
