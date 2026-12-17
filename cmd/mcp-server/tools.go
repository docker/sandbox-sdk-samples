package main

import (
	"context"

	sandbox "github.com/docker/sandbox-sdk/go"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/docker/sandbox-sdk-samples/internal/toolbox"
)

type sandboxRef struct {
	SandboxID string `json:"sandbox_id" jsonschema:"id of the sandbox, from sandbox_create or sandbox_list"`
}

type createInput struct {
	Name string `json:"name,omitempty" jsonschema:"optional display name, unique per account"`
}

type sandboxSummary struct {
	ID     string `json:"sandbox_id"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

type listOutput struct {
	Sandboxes []sandboxSummary `json:"sandboxes"`
}

type deleteOutput struct {
	Deleted string `json:"deleted"`
}

type bashInput struct {
	sandboxRef
	toolbox.BashInput
}

type readFileInput struct {
	sandboxRef
	toolbox.ReadFileInput
}

type writeFileInput struct {
	sandboxRef
	toolbox.WriteFileInput
}

func summary(box *sandbox.Sandbox) sandboxSummary {
	return sandboxSummary{ID: box.ID(), Name: box.DisplayName(), Status: string(box.Status())}
}

func register(s *mcp.Server, reg *registry, tb toolbox.Toolbox) {
	mcp.AddTool(s, &mcp.Tool{Name: "sandbox_create", Description: "Create a fresh, isolated Linux sandbox (a microVM). Takes about 6 seconds."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in createInput) (*mcp.CallToolResult, sandboxSummary, error) {
			box, err := reg.create(ctx, in.Name)
			if err != nil {
				return nil, sandboxSummary{}, err
			}
			return nil, summary(box), nil
		})

	mcp.AddTool(s, &mcp.Tool{Name: "sandbox_list", Description: "List the sandboxes of the account."},
		func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, listOutput, error) {
			out := listOutput{Sandboxes: []sandboxSummary{}}
			for box, err := range reg.client.Sandboxes.List(ctx, sandbox.ListSandboxesOptions{}) {
				if err != nil {
					return nil, listOutput{}, err
				}
				out.Sandboxes = append(out.Sandboxes, summary(box))
			}
			return nil, out, nil
		})

	mcp.AddTool(s, &mcp.Tool{Name: "sandbox_delete", Description: "Delete a sandbox and everything in it."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in sandboxRef) (*mcp.CallToolResult, deleteOutput, error) {
			return nil, deleteOutput{Deleted: in.SandboxID}, reg.delete(ctx, in.SandboxID)
		})

	mcp.AddTool(s, &mcp.Tool{Name: "bash", Description: toolbox.BashDescription},
		func(ctx context.Context, _ *mcp.CallToolRequest, in bashInput) (*mcp.CallToolResult, toolbox.BashOutput, error) {
			box, err := reg.get(ctx, in.SandboxID)
			if err != nil {
				return nil, toolbox.BashOutput{}, err
			}
			out, err := tb.Bash(ctx, box, in.BashInput)
			if err != nil {
				return nil, out, err
			}
			return text(out.Text()), out, nil
		})

	mcp.AddTool(s, &mcp.Tool{Name: "read_file", Description: toolbox.ReadFileDescription},
		func(ctx context.Context, _ *mcp.CallToolRequest, in readFileInput) (*mcp.CallToolResult, toolbox.ReadFileOutput, error) {
			box, err := reg.get(ctx, in.SandboxID)
			if err != nil {
				return nil, toolbox.ReadFileOutput{}, err
			}
			out, err := tb.ReadFile(ctx, box, in.ReadFileInput)
			if err != nil {
				return nil, out, err
			}
			return text(out.Content), out, nil
		})

	mcp.AddTool(s, &mcp.Tool{Name: "write_file", Description: toolbox.WriteFileDescription},
		func(ctx context.Context, _ *mcp.CallToolRequest, in writeFileInput) (*mcp.CallToolResult, toolbox.WriteFileOutput, error) {
			box, err := reg.get(ctx, in.SandboxID)
			if err != nil {
				return nil, toolbox.WriteFileOutput{}, err
			}
			out, err := tb.WriteFile(ctx, box, in.WriteFileInput)
			return nil, out, err
		})
}

// text makes the model-facing content plain text instead of the JSON of the
// structured output, which stays available as structuredContent.
func text(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}
