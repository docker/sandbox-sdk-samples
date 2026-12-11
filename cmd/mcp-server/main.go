// mcp-server gives any MCP client (Claude Desktop, Claude Code, Cursor,
// docker agent, ...) disposable Linux machines: create a sandbox, run
// commands, read and write files, delete it. It speaks MCP over stdio.
//
//	claude mcp add sandboxes -- go run github.com/docker/sandbox-sdk-samples/cmd/mcp-server
//
// Sandboxes it created are deleted when it exits, unless -keep is set.
package main

import (
	"context"
	"flag"
	"log/slog"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/docker/sandbox-sdk-samples/internal/cli"
	"github.com/docker/sandbox-sdk-samples/internal/sbx"
	"github.com/docker/sandbox-sdk-samples/internal/toolbox"
)

func main() {
	keep := flag.Bool("keep", false, "keep the sandboxes this server created when it exits")
	flag.Parse()
	// stdout is the protocol: logs go to stderr.
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))

	cli.Main(func(ctx context.Context) error {
		client, err := sbx.NewClient()
		if err != nil {
			return err
		}
		reg := newRegistry(client)
		if !*keep {
			defer reg.deleteOwned(ctx)
		}

		server := mcp.NewServer(&mcp.Implementation{Name: "sandboxes", Version: "0.1.0"}, &mcp.ServerOptions{
			Instructions: "Each sandbox is an isolated Linux microVM. Create one with sandbox_create, " +
				"then use bash, read_file and write_file with its sandbox_id. Delete it when done.",
		})
		register(server, reg, toolbox.New())
		return server.Run(ctx, &mcp.StdioTransport{})
	})
}
