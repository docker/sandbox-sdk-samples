package workbench

// Steering is what an agent does with a message sent while it works.
type Steering string

const (
	SteerInline    Steering = "steer"     // folds it into the running turn
	SteerQueue     Steering = "queue"     // runs it after the running turn
	SteerInterrupt Steering = "interrupt" // ends the running turn and takes it up
)

// Agent is an agent CLI from a kit, driven through its ACP adapter on stdio.
type Agent struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Vendor      string   `json:"vendor"`
	Description string   `json:"description"`
	Kits        []string `json:"kits"`
	Steering    Steering `json:"steering"`
	// Command starts the adapter. It speaks ACP on stdin and stdout, and logs on stderr.
	Command []string `json:"-"`
}

// Agents lists the agents a session can run.
func Agents() []Agent {
	return []Agent{
		{
			ID: "claude", Name: "Claude Code", Vendor: "Anthropic",
			Description: "Claude Code through its ACP adapter. Messages sent mid-turn steer the running turn.",
			Kits:        []string{"docker.io/sbx/claude:latest", "docker.io/sbx/claude-acp:latest"},
			Command:     []string{"claude-agent-acp"},
			Steering:    SteerInline,
		},
		{
			ID: "codex", Name: "Codex", Vendor: "OpenAI",
			Description: "OpenAI's Codex CLI through its ACP adapter. Messages sent mid-turn run next.",
			Kits:        []string{"docker.io/sbx/codex:latest", "docker.io/sbx/codex-acp:latest"},
			Command:     []string{"codex-acp"},
			Steering:    SteerQueue,
		},
		{
			ID: "docker-agent", Name: "Docker Agent", Vendor: "Docker",
			Description: "Docker's multi-provider agent, serving ACP itself. Messages sent mid-turn take over.",
			Kits:        []string{"docker.io/sbx/docker-agent:latest"},
			Command:     []string{"docker-agent", "serve", "acp"},
			Steering:    SteerInterrupt,
		},
	}
}

// AgentByID finds an agent of the catalog.
func AgentByID(id string) (Agent, bool) {
	for _, a := range Agents() {
		if a.ID == id {
			return a, true
		}
	}
	return Agent{}, false
}
