package parley

import (
	"fmt"
	"strings"
)

// Scenario is a kind of conversation: what each seat is told, whether the
// agents share a workspace, and how it ends.
type Scenario struct {
	ID               string `json:"id"`
	Title            string `json:"title"`
	Summary          string `json:"summary"`
	TopicLabel       string `json:"topic_label"`
	TopicPlaceholder string `json:"topic_placeholder"`
	DefaultTurns     int    `json:"default_turns"`
	// Shared mirrors the speaker's workspace into the other's after each
	// turn, so files are how the agents hand work over.
	Shared bool `json:"shared"`
	// EndsOnAgreement ends the conversation once both agents, one after the
	// other, end a message with the line DONE.
	EndsOnAgreement bool `json:"ends_on_agreement"`
	// Custom takes each seat's brief from the moderator instead of briefs.
	Custom bool `json:"custom"`
	briefs [2]string
}

// The briefs use %[1]s for the speaker, %[2]s for the other agent and %[3]s
// for the topic.
var Scenarios = []Scenario{
	{
		ID: "debate", Title: "Debate", DefaultTurns: 6,
		Summary:          "One argues for, the other against, then each closes.",
		TopicLabel:       "Motion",
		TopicPlaceholder: "Tabs are better than spaces",
		briefs: [2]string{
			"You argue FOR the motion: %[3]q. Make one strong point per message and answer %[2]s's last point directly. Be sharp, specific and fair.",
			"You argue AGAINST the motion: %[3]q. Make one strong point per message and answer %[2]s's last point directly. Be sharp, specific and fair.",
		},
	},
	{
		ID: "build", Title: "Build together", DefaultTurns: 10, Shared: true, EndsOnAgreement: true,
		Summary:          "One builds, the other reviews and tests, in a shared workspace.",
		TopicLabel:       "Task",
		TopicPlaceholder: "A Python CLI that converts Markdown tables to CSV, with tests",
		briefs: [2]string{
			"You are the implementer of the task: %[3]q. Write the code in your workspace, run it, and tell %[2]s what you did and what to check. Fix what %[2]s reports.",
			"You are the reviewer and tester of the task: %[3]q. Read and run what %[2]s wrote in your workspace (it is a copy of theirs), write or run tests, fix small issues yourself, and report what you found and what remains.",
		},
	},
	{
		ID: "brainstorm", Title: "Brainstorm", DefaultTurns: 8,
		Summary:          "Build on each other's ideas, then converge on the best one.",
		TopicLabel:       "Question",
		TopicPlaceholder: "Product ideas that only make sense with disposable microVMs",
		briefs: [2]string{
			"Brainstorm with %[2]s about: %[3]q. Add one new idea per message, build on theirs, and push toward the most promising one.",
			"Brainstorm with %[2]s about: %[3]q. Challenge and improve their ideas, add your own, and push toward the most promising one.",
		},
	},
	{
		ID: "custom", Title: "Free form", DefaultTurns: 6, Custom: true,
		Summary:          "Write each agent's instructions yourself.",
		TopicLabel:       "Opening message",
		TopicPlaceholder: "Introduce yourselves, then decide together what to build in 4 turns.",
	},
}

func ScenarioByID(id string) (Scenario, bool) {
	for _, s := range Scenarios {
		if s.ID == id {
			return s, true
		}
	}
	return Scenario{}, false
}

// Brief is what the agent in seat is told about its role.
func (s Scenario) Brief(seat int, speaker, other, topic string, custom [2]string) string {
	if s.Custom {
		return strings.TrimSpace(custom[seat])
	}
	return fmt.Sprintf(s.briefs[seat], speaker, other, topic)
}

// maxPrompt bounds a prompt, which travels as one command-line argument:
// Linux refuses an argument above 128 KiB.
const maxPrompt = 96 << 10

// Prompt builds what the speaker is sent for its turn: who it is, its role,
// the conversation so far (the oldest messages dropped first when it is
// too long), and what to answer.
func Prompt(s Scenario, seat int, names [2]string, topic string, custom [2]string, transcript []Message, last bool) string {
	speaker, other := names[seat], names[1-seat]
	var head strings.Builder
	fmt.Fprintf(&head, "You are %s, an AI agent working in your own Linux sandbox, in a live conversation with %s, another AI agent in a sandbox of its own. A human moderator watches and may step in; follow the moderator.\n\n", speaker, other)
	if brief := s.Brief(seat, speaker, other, topic, custom); brief != "" {
		head.WriteString("Your role: " + brief + "\n\n")
	}
	if s.Shared {
		fmt.Fprintf(&head, "Your workspace %s is shared with %s: after your turn it is copied over theirs, and theirs over yours after their turn. Files are how you hand work over; mention the ones you changed.\n\n", Workspace, other)
	}
	fmt.Fprintf(&head, "Write your next message to %s only: no preamble, no stage directions, no signature. Keep it under 150 words unless you are showing code or results.", other)
	if s.EndsOnAgreement {
		head.WriteString(" When you consider the task complete and verified, end your message with a line containing only DONE; the conversation ends when you both do.")
	}
	if last {
		head.WriteString(" This is your last message in this conversation: conclude.")
	}
	head.WriteString("\n\nThe conversation so far:\n")

	tail := fmt.Sprintf("\nYour message to %s:", other)
	budget := maxPrompt - head.Len() - len(tail)
	lines := make([]string, 0, len(transcript))
	used, dropped := 0, false
	for i := len(transcript) - 1; i >= 0; i-- {
		line := fmt.Sprintf("\n[%s] %s\n", transcript[i].Speaker, transcript[i].Text)
		if used+len(line) > budget {
			dropped = true
			break
		}
		lines = append(lines, line)
		used += len(line)
	}
	var out strings.Builder
	out.WriteString(head.String())
	if dropped {
		out.WriteString("\n[earlier messages omitted]\n")
	}
	for i := len(lines) - 1; i >= 0; i-- {
		out.WriteString(lines[i])
	}
	out.WriteString(tail)
	return out.String()
}

// saysDone reports whether a message ends with the DONE line.
func saysDone(text string) bool {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(strings.Trim(lines[len(lines)-1], "*_`")) == "DONE"
}
