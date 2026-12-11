package agent

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/anthropics/anthropic-sdk-go"
	sandbox "github.com/docker/sandbox-sdk/go"
	"github.com/google/jsonschema-go/jsonschema"

	"github.com/docker/sandbox-sdk-samples/internal/toolbox"
)

// tool adapts one toolbox operation to the Messages API: its definition
// and a dispatcher from the model's JSON input to a text result.
type tool struct {
	def  anthropic.ToolParam
	call func(ctx context.Context, input json.RawMessage) (string, error)
}

// newTool derives the input schema from the Go type the toolbox takes, the
// same type the MCP server exposes, so both frontends always agree.
func newTool[In any](name, description string, fn func(context.Context, In) (string, error)) tool {
	schema, err := jsonschema.For[In](nil)
	if err != nil {
		panic(fmt.Sprintf("tool %s: %v", name, err))
	}
	return tool{
		def: anthropic.ToolParam{
			Name:        name,
			Description: anthropic.String(description),
			InputSchema: anthropic.ToolInputSchemaParam{Properties: schema.Properties, Required: schema.Required},
		},
		call: func(ctx context.Context, raw json.RawMessage) (string, error) {
			var in In
			if err := json.Unmarshal(raw, &in); err != nil {
				return "", fmt.Errorf("invalid input: %w", err)
			}
			return fn(ctx, in)
		},
	}
}

// tools binds the toolbox to one sandbox.
func tools(tb toolbox.Toolbox, box *sandbox.Sandbox) map[string]tool {
	list := []tool{
		newTool("bash", toolbox.BashDescription, func(ctx context.Context, in toolbox.BashInput) (string, error) {
			out, err := tb.Bash(ctx, box, in)
			return out.Text(), err
		}),
		newTool("read_file", toolbox.ReadFileDescription, func(ctx context.Context, in toolbox.ReadFileInput) (string, error) {
			out, err := tb.ReadFile(ctx, box, in)
			return out.Content, err
		}),
		newTool("write_file", toolbox.WriteFileDescription, func(ctx context.Context, in toolbox.WriteFileInput) (string, error) {
			out, err := tb.WriteFile(ctx, box, in)
			return fmt.Sprintf("wrote %d bytes to %s", out.Bytes, in.Path), err
		}),
	}
	m := make(map[string]tool, len(list))
	for _, t := range list {
		m[t.def.Name] = t
	}
	return m
}
