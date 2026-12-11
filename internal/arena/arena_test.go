package arena

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func feedAll(p Parser, lines ...string) []Event {
	var events []Event
	for _, l := range lines {
		events = append(events, p.Feed([]byte(l))...)
	}
	return events
}

func TestClaudeParser(t *testing.T) {
	p := newClaudeParser()
	events := feedAll(p,
		`{"type":"system","subtype":"init","cwd":"/home/agent/workspace","model":"claude-opus-5-5"}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"toolu_1","name":"Bash","input":{"command":"echo 'print(\"hi\")' > hello.py && python3 hello.py","description":"Create hello.py and run it"}}]}}`,
		`{"type":"user","message":{"role":"user","content":[{"tool_use_id":"toolu_1","type":"tool_result","content":"hi","is_error":false}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"toolu_2","name":"Write","input":{"file_path":"/home/agent/workspace/app.py","content":"x"}}]}}`,
		`{"type":"user","message":{"content":[{"tool_use_id":"toolu_2","type":"tool_result","content":[{"type":"text","text":"boom"}],"is_error":true}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"I created hello.py.\nIt printed hi."}]}}`,
		`{"type":"result","subtype":"success","is_error":false,"num_turns":3,"result":"Done: hello.py prints hi.","total_cost_usd":0.036,"usage":{"input_tokens":4,"cache_creation_input_tokens":5530,"cache_read_input_tokens":28673,"output_tokens":145}}`,
		`not json at all`,
	)
	if len(events) != 7 {
		t.Fatalf("got %d events: %+v", len(events), events)
	}
	if e := events[1]; e.Kind != EventCommand || e.Status != StatusRunning || !strings.HasPrefix(e.Title, "$ echo") {
		t.Errorf("bash call = %+v", e)
	}
	if e := events[2]; e.ID != "toolu_1" || e.Status != StatusOK || e.Output != "hi" || !e.updates {
		t.Errorf("bash result = %+v", e)
	}
	if e := events[3]; e.Kind != EventFile || e.Title != "Write app.py" || e.Files[0] != "/home/agent/workspace/app.py" {
		t.Errorf("write call = %+v", e)
	}
	if e := events[4]; e.Status != StatusFailed || e.Output != "boom" {
		t.Errorf("failed result = %+v", e)
	}
	if e := events[5]; e.Kind != EventMessage || e.Title != "I created hello.py. …" {
		t.Errorf("message = %+v", e)
	}
	res := events[6]
	if res.Kind != EventResult || res.Usage == nil || res.Usage.CostUSD != 0.036 || res.Usage.InputTokens != 5534 || res.Usage.CachedTokens != 28673 {
		t.Errorf("result = %+v (usage %+v)", res, res.Usage)
	}
	if p.Summary() != "Done: hello.py prints hi." {
		t.Errorf("summary = %q", p.Summary())
	}

	var s Stats
	for _, e := range events {
		s.Apply(e)
	}
	if s.Commands != 1 || s.ToolCalls != 1 || s.Messages != 1 || s.FailedSteps != 1 || len(s.FilesTouched) != 1 {
		t.Errorf("stats = %+v", s)
	}
}

func TestClaudeParserPlan(t *testing.T) {
	events := feedAll(newClaudeParser(),
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t","name":"TodoWrite","input":{"todos":[{"content":"Write tests","status":"completed"},{"content":"Implement","status":"in_progress"}]}}]}}`)
	if len(events) != 1 || events[0].Kind != EventPlan || events[0].Detail != "✓ Write tests\n▸ Implement" {
		t.Fatalf("plan = %+v", events)
	}
}

func TestClaudeParserErrorResult(t *testing.T) {
	events := feedAll(newClaudeParser(), `{"type":"result","subtype":"error_max_turns","is_error":true,"num_turns":50}`)
	if len(events) != 1 || events[0].Kind != EventError || events[0].Status != StatusFailed {
		t.Fatalf("events = %+v", events)
	}
}

func TestCodexParser(t *testing.T) {
	p := newCodexParser()
	events := feedAll(p,
		`{"type":"thread.started","thread_id":"01a2"}`,
		`{"type":"turn.started"}`,
		`{"type":"item.completed","item":{"id":"item_0","type":"agent_message","text":"I’ll create hello.py and run it."}}`,
		`{"type":"item.started","item":{"id":"item_1","type":"command_execution","command":"/bin/sh -lc \"python3 hello.py\"","aggregated_output":"","exit_code":null,"status":"in_progress"}}`,
		`{"type":"item.completed","item":{"id":"item_1","type":"command_execution","command":"/bin/sh -lc \"python3 hello.py\"","aggregated_output":"hi\n","exit_code":0,"status":"completed"}}`,
		`{"type":"item.started","item":{"id":"item_2","type":"command_execution","command":"pytest","exit_code":null,"status":"in_progress"}}`,
		`{"type":"item.completed","item":{"id":"item_2","type":"command_execution","command":"pytest","aggregated_output":"1 failed","exit_code":1,"status":"failed"}}`,
		`{"type":"item.completed","item":{"id":"item_3","type":"file_change","changes":[{"path":"/w/a.py","kind":"add"},{"path":"/w/b.py","kind":"update"}],"status":"completed"}}`,
		`{"type":"item.completed","item":{"id":"item_4","type":"agent_message","text":"Created hello.py; it prints hi."}}`,
		`{"type":"turn.completed","usage":{"input_tokens":28233,"cached_input_tokens":14054,"output_tokens":86}}`,
	)
	if len(events) != 9 {
		t.Fatalf("got %d events: %+v", len(events), events)
	}
	if e := events[2]; e.Kind != EventCommand || e.Title != "$ python3 hello.py" || e.Status != StatusRunning {
		t.Errorf("command start = %+v", e)
	}
	if e := events[3]; e.ID != events[2].ID || e.Status != StatusOK || e.Output != "hi\n" || !e.updates {
		t.Errorf("command end = %+v", e)
	}
	if e := events[5]; e.Status != StatusFailed {
		t.Errorf("failed command = %+v", e)
	}
	if e := events[6]; e.Kind != EventFile || e.Title != "add a.py, update b.py" || len(e.Files) != 2 {
		t.Errorf("file change = %+v", e)
	}
	if e := events[8]; e.Kind != EventResult || e.Usage.InputTokens != 14179 || e.Usage.CachedTokens != 14054 {
		t.Errorf("turn = %+v (usage %+v)", e, e.Usage)
	}
	if p.Summary() != "Created hello.py; it prints hi." {
		t.Errorf("summary = %q", p.Summary())
	}

	var s Stats
	for _, e := range events {
		s.Apply(e)
	}
	if s.Commands != 2 || s.ToolCalls != 1 || s.Messages != 2 || s.FailedSteps != 1 || len(s.FilesTouched) != 2 {
		t.Errorf("stats = %+v", s)
	}
}

func TestUnwrapShell(t *testing.T) {
	for in, want := range map[string]string{
		`/bin/bash -lc "ls -la"`:        "ls -la",
		`/bin/sh -lc 'echo hi'`:         "echo hi",
		`/bin/sh -lc "echo \"quoted\""`: `echo "quoted"`,
		`pytest -q`:                     "pytest -q",
	} {
		if got := unwrapShell(in); got != want {
			t.Errorf("unwrapShell(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseNumstat(t *testing.T) {
	s := parseNumstat("10\t2\tapp.py\n-\t-\tlogo.png\n3\t0\tdir/with tab\tname.py\n")
	if len(s.Files) != 3 || s.Added != 13 || s.Removed != 2 || !s.Files[1].Binary || s.Files[2].Path != "dir/with tab\tname.py" {
		t.Fatalf("summary = %+v", s)
	}
	if empty := parseNumstat(""); len(empty.Files) != 0 || empty.Files == nil {
		t.Fatalf("empty = %+v", empty)
	}
}

func TestLineBuffer(t *testing.T) {
	var b lineBuffer
	var lines []string
	collect := func(l []byte) { lines = append(lines, string(l)) }
	b.write([]byte(`{"a":`), collect)
	b.write([]byte("1}\r\n\n{\"b\""), collect)
	b.write([]byte(":2}\npartial"), collect)
	b.flush(collect)
	if strings.Join(lines, "|") != `{"a":1}|{"b":2}|partial` {
		t.Fatalf("lines = %q", lines)
	}
}

func TestClipAndTailKeepRunes(t *testing.T) {
	if got := clip("héllo", 2); got != "h…" {
		t.Errorf("clip = %q", got)
	}
	if got := tail("héllo", 4); got != "…llo" {
		t.Errorf("tail = %q", got)
	}
}

func TestConfigNormalize(t *testing.T) {
	c := Config{Task: " build it ", Repo: "https://github.com/octocat/Hello-World.git", AgentIDs: []string{"codex"}}
	if err := c.normalize(); err != nil {
		t.Fatal(err)
	}
	if c.Task != "build it" || c.Repo != "octocat/Hello-World" || c.AgentTimeout == 0 || c.SandboxTimeout == 0 {
		t.Errorf("normalized = %+v", c)
	}
	for _, bad := range []Config{
		{AgentIDs: []string{"codex"}},
		{Task: "x"},
		{Task: "x", AgentIDs: []string{"nope"}},
		{Task: "x", AgentIDs: []string{"codex"}, Repo: "just-a-name"},
	} {
		if bad.normalize() == nil {
			t.Errorf("normalize(%+v) accepted it", bad)
		}
	}
}

func TestContestPromptNeverStartsWithDash(t *testing.T) {
	if p := contestPrompt("--help", "pytest"); strings.HasPrefix(p, "-") || !strings.Contains(p, "`pytest`") || !strings.HasSuffix(p, "--help") {
		t.Fatalf("prompt = %q", p)
	}
}

func TestHeuristicJudge(t *testing.T) {
	diff := &DiffSummary{Files: []DiffFile{{Path: "a.py", Added: 10}}, Added: 10}
	brief := Brief{Verify: "pytest", Entries: []Entry{
		{LaneID: "slow-pass", Agent: "Slow", Phase: PhaseDone, Duration: 10 * time.Minute, Diff: diff, Verify: &VerifyResult{Passed: true}},
		{LaneID: "fast-fail", Agent: "Fast", Phase: PhaseDone, Duration: time.Minute, Diff: diff, Verify: &VerifyResult{ExitCode: 1}},
		{LaneID: "nothing", Agent: "Idle", Phase: PhaseFailed, Verify: &VerifyResult{ExitCode: 1}},
	}}
	var said strings.Builder
	v, err := HeuristicJudge{}.Judge(context.Background(), brief, func(s string) { said.WriteString(s) })
	if err != nil {
		t.Fatal(err)
	}
	if v.WinnerID != "slow-pass" || v.Scores[0].Rank != 1 || v.Scores[2].LaneID != "nothing" {
		t.Fatalf("verdict = %+v", v)
	}
	if !strings.Contains(said.String(), "**Slow**") {
		t.Errorf("commentary = %q", said.String())
	}
}

type failingJudge struct{}

func (failingJudge) Name() string { return "Flaky" }
func (failingJudge) Judge(context.Context, Brief, func(string)) (Verdict, error) {
	return Verdict{}, context.DeadlineExceeded
}

func TestFallbackJudge(t *testing.T) {
	var said strings.Builder
	v, err := FallbackJudge{Primary: failingJudge{}, Secondary: HeuristicJudge{}}.Judge(context.Background(),
		Brief{Entries: []Entry{{LaneID: "a", Agent: "A", Phase: PhaseDone}}}, func(s string) { said.WriteString(s) })
	if err != nil || v.WinnerID != "a" || !strings.Contains(said.String(), "Flaky could not judge") {
		t.Fatalf("verdict = %+v, err = %v, said %q", v, err, said.String())
	}
}

func TestDecodeVerdict(t *testing.T) {
	brief := Brief{Entries: []Entry{{LaneID: "a", Agent: "A"}, {LaneID: "b", Agent: "B"}}}
	input, _ := json.Marshal(map[string]any{
		"summary": "B wins.",
		"scores": []map[string]any{
			{"lane_id": "a", "points": 40, "headline": "meh", "strengths": "", "weaknesses": "bugs"},
			{"lane_id": "b", "points": 140, "headline": "great", "strengths": "tests", "weaknesses": ""},
			{"lane_id": "ghost", "points": 99, "headline": "?", "strengths": "", "weaknesses": ""},
		},
	})
	v, err := decodeVerdict("J", input, brief)
	if err != nil {
		t.Fatal(err)
	}
	if v.WinnerID != "b" || len(v.Scores) != 2 || v.Scores[0].Points != 100 || v.Scores[1].Rank != 2 {
		t.Fatalf("verdict = %+v", v)
	}
}

func TestRenderBriefSharesBudget(t *testing.T) {
	big := strings.Repeat("+x\n", patchBudget)
	diff := &DiffSummary{Files: []DiffFile{{Path: "x"}}}
	out := renderBrief(Brief{Task: "t", Entries: []Entry{
		{LaneID: "a", Agent: "A", Diff: diff, Patch: big},
		{LaneID: "b", Agent: "B", Diff: diff, Patch: big},
		{LaneID: "c", Agent: "C"},
	}})
	if len(out) > patchBudget+5000 || !strings.Contains(out, "(no changes)") {
		t.Fatalf("brief is %d bytes", len(out))
	}
}

func TestCatalogIsConsistent(t *testing.T) {
	seen := map[string]bool{}
	for _, a := range Catalog() {
		if seen[a.ID] || a.argv == nil || a.newParser == nil || a.Kit == "" {
			t.Errorf("agent %+v is incomplete or duplicated", a)
		}
		seen[a.ID] = true
		if argv := a.argv("task"); argv[len(argv)-1] != "task" {
			t.Errorf("%s argv = %q", a.ID, argv)
		}
	}
}

func TestHoldUntilAttachedKeepsArguments(t *testing.T) {
	argv := holdUntilAttached([]string{"claude", "-p", "a 'quoted' $prompt"})
	if argv[0] != "sh" || argv[3] != "arena" || argv[4] != "claude" || argv[6] != "a 'quoted' $prompt" {
		t.Fatalf("argv = %q", argv)
	}
}
