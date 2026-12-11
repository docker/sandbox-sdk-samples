package arena

import (
	"fmt"
	"strings"
)

// Kit references of the agents and of the repository mixin.
const (
	claudeKit      = "docker.io/sbx/claude:latest"
	codexKit       = "docker.io/sbx/codex:latest"
	githubCloneKit = "docker.io/sbx/github-clone:latest"
)

// Agent is a contestant: an agent CLI from a kit, run headless with one configuration.
type Agent struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Vendor string `json:"vendor"`
	Model  string `json:"model"`
	Kit    string `json:"kit"`
	Color  string `json:"color"`
	Blurb  string `json:"blurb"`

	argv      func(prompt string) []string
	newParser func() Parser
}

// Catalog lists the agents the arena knows how to run.
func Catalog() []Agent {
	return []Agent{
		claudeAgent("claude-opus", "Claude Opus", "opus", "#d97757", "Anthropic's most capable model, driving Claude Code."),
		claudeAgent("claude-sonnet", "Claude Sonnet", "sonnet", "#e8a87c", "Fast and sharp — Claude Code on Sonnet."),
		claudeAgent("claude-haiku", "Claude Haiku", "haiku", "#f2cc8f", "The underdog. Small, quick, surprisingly scrappy."),
		codexAgent("codex", "Codex", "", "#10a37f", "OpenAI's Codex CLI with its default model."),
		codexAgent("codex-high", "Codex High", "high", "#5fd3b0", "Codex with reasoning effort turned all the way up."),
	}
}

// AgentByID finds an agent of the catalog.
func AgentByID(id string) (Agent, bool) {
	for _, a := range Catalog() {
		if a.ID == id {
			return a, true
		}
	}
	return Agent{}, false
}

func claudeAgent(id, name, model, color, blurb string) Agent {
	return Agent{
		ID: id, Name: name, Vendor: "Anthropic", Model: model, Kit: claudeKit, Color: color, Blurb: blurb,
		argv: func(prompt string) []string {
			return []string{"claude", "-p", "--output-format", "stream-json", "--verbose",
				"--dangerously-skip-permissions", "--model", model, prompt}
		},
		newParser: newClaudeParser,
	}
}

func codexAgent(id, name, effort, color, blurb string) Agent {
	model := "default"
	if effort != "" {
		model = "reasoning " + effort
	}
	return Agent{
		ID: id, Name: name, Vendor: "OpenAI", Model: model, Kit: codexKit, Color: color, Blurb: blurb,
		argv: func(prompt string) []string {
			argv := []string{"codex", "exec", "--json", "--dangerously-bypass-approvals-and-sandbox", "--skip-git-repo-check"}
			if effort != "" {
				argv = append(argv, "-c", fmt.Sprintf("model_reasoning_effort=%q", effort))
			}
			return append(argv, prompt)
		},
		newParser: newCodexParser,
	}
}

// contestPrompt frames the task for an agent that works alone, with no one to answer it.
func contestPrompt(task, verify string) string {
	var b strings.Builder
	b.WriteString("You are one of several AI coding agents competing on the same task, each in an identical, isolated sandbox. ")
	b.WriteString("Work autonomously in the current directory: no human will answer questions, so make reasonable assumptions. ")
	b.WriteString("Deliver a complete, working, tested change. Do not commit; leave your changes in the working tree.")
	if verify != "" {
		fmt.Fprintf(&b, " A judge will run `%s` in this directory after you finish, so make sure it passes.", verify)
	}
	b.WriteString(" When you are done, reply with a short summary of what you built and how you verified it.\n\nTask:\n")
	b.WriteString(strings.TrimSpace(task))
	return b.String()
}
