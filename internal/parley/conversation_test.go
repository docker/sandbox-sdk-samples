package parley

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeSpeaker struct {
	name    string
	mu      sync.Mutex
	prompts []string
	answer  func(n int) string
	block   bool // waits for ctx to end, as a long turn would
}

func (f *fakeSpeaker) Name() string { return f.name }

func (f *fakeSpeaker) Say(ctx context.Context, prompt string, activity func(string)) (string, error) {
	f.mu.Lock()
	f.prompts = append(f.prompts, prompt)
	n := len(f.prompts)
	f.mu.Unlock()
	activity(f.name + " working")
	if f.block {
		<-ctx.Done()
		return "", ctx.Err()
	}
	return f.answer(n), nil
}

func (f *fakeSpeaker) ResetWorkspace(context.Context) error { return nil }

func (f *fakeSpeaker) lastPrompt() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.prompts[len(f.prompts)-1]
}

type recorder struct {
	mu       sync.Mutex
	messages []Message
	states   []State
}

func (r *recorder) Message(m Message)    { r.mu.Lock(); r.messages = append(r.messages, m); r.mu.Unlock() }
func (r *recorder) Activity(int, string) {}
func (r *recorder) State(s State)        { r.mu.Lock(); r.states = append(r.states, s); r.mu.Unlock() }

func (r *recorder) speakers() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var names []string
	for _, m := range r.messages {
		names = append(names, m.Speaker)
	}
	return strings.Join(names, ",")
}

func say(text string) func(int) string { return func(int) string { return text } }

func TestTheAgentsTakeTurnsFromTheFirstSeatUntilTheTurnsAreUsed(t *testing.T) {
	a, b := &fakeSpeaker{name: "A", answer: say("point")}, &fakeSpeaker{name: "B", answer: say("counter")}
	rec := &recorder{}
	c, err := NewConversation(Config{Scenario: "debate", Topic: "motion", Turns: 3, First: 1}, [2]Speaker{a, b}, nil, rec)
	if err != nil {
		t.Fatal(err)
	}

	c.Run(context.Background())

	if got := rec.speakers(); got != "Moderator,B,A,B" {
		t.Fatalf("speakers = %s", got)
	}
	if st := c.State(); st.Phase != PhaseFinished || st.Turn != 3 {
		t.Fatalf("state = %+v", st)
	}
	if !strings.Contains(b.lastPrompt(), "This is your last message") {
		t.Fatal("the last turn was not told it is the last")
	}
}

func TestABuildEndsWhenBothAgentsSayDoneAndMirrorsAfterEachTurn(t *testing.T) {
	a := &fakeSpeaker{name: "A", answer: func(n int) string {
		if n == 2 {
			return "all good\nDONE"
		}
		return "wrote main.py"
	}}
	b := &fakeSpeaker{name: "B", answer: say("tests pass\n**DONE**")}
	var mirrors []string
	mirror := func(_ context.Context, from, to int) error {
		mirrors = append(mirrors, string(rune('A'+from))+">"+string(rune('A'+to)))
		return nil
	}
	rec := &recorder{}
	c, _ := NewConversation(Config{Scenario: "build", Topic: "a CLI", Turns: 10}, [2]Speaker{a, b}, mirror, rec)

	c.Run(context.Background())

	if got := rec.speakers(); got != "Moderator,A,B,A" {
		t.Fatalf("speakers = %s", got)
	}
	if st := c.State(); st.Phase != PhaseFinished || !strings.Contains(st.Reason, "done") {
		t.Fatalf("state = %+v", st)
	}
	if got := strings.Join(mirrors, ","); got != "A>B,B>A,A>B" {
		t.Fatalf("mirrors = %s", got)
	}
}

func TestDoneDoesNotEndTheBuildWhenTheModeratorSpokeInBetween(t *testing.T) {
	c := &Conversation{transcript: []Message{
		{Speaker: "A", Seat: 0, Text: "DONE"},
		{Speaker: Moderator, Seat: -1, Text: "add a README"},
		{Speaker: "B", Seat: 1, Text: "DONE"},
	}}

	if c.agreed() {
		t.Fatal("agreed across a moderator message")
	}
}

func TestAnInterjectionReachesTheNextSpeakersPrompt(t *testing.T) {
	b := &fakeSpeaker{name: "B", answer: say("ok")}
	var c *Conversation
	a := &fakeSpeaker{name: "A", answer: func(int) string {
		_ = c.Interject("be brief")
		return "hello"
	}}
	c, _ = NewConversation(Config{Scenario: "brainstorm", Topic: "ideas", Turns: 2}, [2]Speaker{a, b}, nil, &recorder{})

	c.Run(context.Background())

	if !strings.Contains(b.lastPrompt(), "[Moderator] be brief") {
		t.Fatalf("prompt = %s", b.lastPrompt())
	}
}

func TestStopInterruptsTheAgentThatSpeaks(t *testing.T) {
	a := &fakeSpeaker{name: "A", block: true}
	c, _ := NewConversation(Config{Scenario: "debate", Topic: "m", Turns: 4}, [2]Speaker{a, &fakeSpeaker{name: "B"}}, nil, &recorder{})
	done := make(chan struct{})
	go func() { c.Run(context.Background()); close(done) }()
	for c.State().Step != "thinking" {
		time.Sleep(time.Millisecond)
	}

	c.Stop()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Run did not return after Stop")
	}
	if st := c.State(); st.Phase != PhaseStopped {
		t.Fatalf("state = %+v", st)
	}
}

func TestPromptDropsTheOldestMessagesFirstWhenTooLong(t *testing.T) {
	big := strings.Repeat("x", maxPrompt/3)
	transcript := []Message{{Speaker: "A", Text: "first " + big}, {Speaker: "B", Text: "second " + big}, {Speaker: "A", Text: "third " + big}}

	p := Prompt(Scenarios[0], 1, [2]string{"A", "B"}, "m", [2]string{}, transcript, false)

	if len(p) > maxPrompt || strings.Contains(p, "first ") || !strings.Contains(p, "third ") || !strings.Contains(p, "omitted") {
		t.Fatalf("len %d, first kept %v, third kept %v", len(p), strings.Contains(p, "first "), strings.Contains(p, "third "))
	}
}
