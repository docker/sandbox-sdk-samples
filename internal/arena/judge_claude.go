package arena

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/anthropics/anthropic-sdk-go"
)

// DefaultJudgeModel is the model ClaudeJudge uses unless ARENA_JUDGE_MODEL names another.
const DefaultJudgeModel = anthropic.ModelClaudeSonnet5

// patchBudget bounds the diff text the judge reads across all entries.
const patchBudget = 120_000

// ClaudeJudge reviews every diff with Claude through the Anthropic API: it streams a commentary,
// then submits its scores through a tool, so the verdict is structured rather than parsed from prose.
type ClaudeJudge struct {
	client anthropic.Client
	model  anthropic.Model
}

// NewJudge picks Claude as the judge when ANTHROPIC_API_KEY is set, with the heuristic scorekeeper
// stepping in if Claude fails; otherwise the scorekeeper alone.
func NewJudge() Judge {
	if os.Getenv("ANTHROPIC_API_KEY") == "" {
		return HeuristicJudge{}
	}
	model := anthropic.Model(os.Getenv("ARENA_JUDGE_MODEL"))
	if model == "" {
		model = DefaultJudgeModel
	}
	return FallbackJudge{Primary: &ClaudeJudge{client: anthropic.NewClient(), model: model}, Secondary: HeuristicJudge{}}
}

func (j *ClaudeJudge) Name() string { return "Claude (" + string(j.model) + ")" }

const judgeSystem = `You are the head judge of Agent Arena, where AI coding agents race on the same task in identical sandboxes.
You review each contestant's actual diff, its verification result and its own summary, then rank them.
Judge what was delivered, not what was claimed: correctness first, then completeness against the task, then code quality and tests, then efficiency (time, cost).
A contestant whose verification failed or that changed nothing cannot win unless every contestant did the same.

First write your commentary in Markdown: a punchy, specific review of 150 to 300 words that a staff engineer would respect and a sports fan would enjoy. Name concrete things from the diffs.
Then call submit_verdict exactly once.`

func (j *ClaudeJudge) Judge(ctx context.Context, b Brief, say func(string)) (Verdict, error) {
	var laneIDs []string
	for _, e := range b.Entries {
		laneIDs = append(laneIDs, e.LaneID)
	}
	tool := anthropic.ToolParam{
		Name:        "submit_verdict",
		Description: anthropic.String("Submit the final ranking of every contestant."),
		InputSchema: anthropic.ToolInputSchemaParam{
			Properties: map[string]any{
				"summary": map[string]any{"type": "string", "description": "One sentence announcing the winner and why."},
				"scores": map[string]any{
					"type": "array",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"lane_id":    map[string]any{"type": "string", "enum": laneIDs},
							"points":     map[string]any{"type": "integer", "minimum": 0, "maximum": 100},
							"headline":   map[string]any{"type": "string", "description": "A few words that capture this contestant's run."},
							"strengths":  map[string]any{"type": "string"},
							"weaknesses": map[string]any{"type": "string"},
						},
						"required": []string{"lane_id", "points", "headline", "strengths", "weaknesses"},
					},
				},
			},
			Required: []string{"summary", "scores"},
		},
	}

	stream := j.client.Messages.NewStreaming(ctx, anthropic.MessageNewParams{
		Model:     j.model,
		MaxTokens: 4096,
		System:    []anthropic.TextBlockParam{{Text: judgeSystem}},
		Messages:  []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock(renderBrief(b)))},
		Tools:     []anthropic.ToolUnionParam{{OfTool: &tool}},
	})
	defer func() { _ = stream.Close() }()

	var message anthropic.Message
	for stream.Next() {
		event := stream.Current()
		if err := message.Accumulate(event); err != nil {
			return Verdict{}, err
		}
		if delta, ok := event.AsAny().(anthropic.ContentBlockDeltaEvent); ok {
			if text, ok := delta.Delta.AsAny().(anthropic.TextDelta); ok {
				say(text.Text)
			}
		}
	}
	if err := stream.Err(); err != nil {
		return Verdict{}, err
	}

	for _, block := range message.Content {
		use, ok := block.AsAny().(anthropic.ToolUseBlock)
		if !ok || use.Name != tool.Name {
			continue
		}
		return decodeVerdict(j.Name(), use.Input, b)
	}
	return Verdict{}, errors.New("the judge gave no verdict")
}

func decodeVerdict(judge string, input json.RawMessage, b Brief) (Verdict, error) {
	var in struct {
		Summary string `json:"summary"`
		Scores  []struct {
			LaneID     string `json:"lane_id"`
			Points     int    `json:"points"`
			Headline   string `json:"headline"`
			Strengths  string `json:"strengths"`
			Weaknesses string `json:"weaknesses"`
		} `json:"scores"`
	}
	if err := json.Unmarshal(input, &in); err != nil {
		return Verdict{}, fmt.Errorf("read the verdict: %w", err)
	}
	v := Verdict{Judge: judge, Summary: in.Summary}
	for _, s := range in.Scores {
		if entryName(b, s.LaneID) == s.LaneID {
			continue // not a contestant
		}
		v.Scores = append(v.Scores, Score{LaneID: s.LaneID, Points: max(0, min(100, s.Points)), Headline: s.Headline, Strengths: s.Strengths, Weaknesses: s.Weaknesses})
	}
	if len(v.Scores) == 0 {
		return Verdict{}, errors.New("the verdict scored no contestant")
	}
	v.rank()
	return v, nil
}

// renderBrief lays the race out for the judge, sharing the diff budget between contestants.
func renderBrief(b Brief) string {
	var s strings.Builder
	fmt.Fprintf(&s, "# Task\n\n%s\n\n", b.Task)
	if b.Repo != "" {
		fmt.Fprintf(&s, "Repository: github.com/%s\n\n", b.Repo)
	}
	if b.Verify != "" {
		fmt.Fprintf(&s, "Verification command: `%s`\n\n", b.Verify)
	}
	perEntry := patchBudget / max(1, len(b.Entries))
	for _, e := range b.Entries {
		fmt.Fprintf(&s, "# Contestant `%s`: %s (model: %s)\n\n", e.LaneID, e.Agent, e.Model)
		fmt.Fprintf(&s, "- Outcome: %s", e.Phase)
		if e.Error != "" {
			fmt.Fprintf(&s, " (%s)", e.Error)
		}
		fmt.Fprintf(&s, "\n- Agent time: %s\n- Tool calls: %d, shell commands: %d, failed steps: %d\n",
			e.Duration.Round(1e9), e.Stats.ToolCalls, e.Stats.Commands, e.Stats.FailedSteps)
		if e.Stats.Usage.CostUSD > 0 {
			fmt.Fprintf(&s, "- Cost: $%.3f\n", e.Stats.Usage.CostUSD)
		}
		if e.Verify != nil {
			result := "PASSED"
			if !e.Verify.Passed {
				result = fmt.Sprintf("FAILED (exit %d)", e.Verify.ExitCode)
			}
			fmt.Fprintf(&s, "- Verification: %s\n\n```\n%s\n```\n", result, tail(e.Verify.Output, 2500))
		}
		fmt.Fprintf(&s, "\n## Its own summary\n\n%s\n\n## Its diff\n\n", orNone(e.Summary))
		if !e.changed() {
			s.WriteString("(no changes)\n\n")
			continue
		}
		fmt.Fprintf(&s, "```diff\n%s\n```\n\n", clip(e.Patch, perEntry))
	}
	return s.String()
}

func orNone(s string) string {
	if strings.TrimSpace(s) == "" {
		return "(none)"
	}
	return s
}
