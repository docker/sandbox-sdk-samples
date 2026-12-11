// sbxdash is a terminal dashboard for your sandboxes: see them all live,
// create, start, stop, rename, renew and delete them, drop into a shell,
// run commands, start background jobs and follow their output, without
// leaving the keyboard.
//
//	sbxdash
//
// Press ? inside for every key.
package main

import (
	"context"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/docker/sandbox-sdk-samples/cmd/sbxdash/ui"
	"github.com/docker/sandbox-sdk-samples/internal/cli"
	"github.com/docker/sandbox-sdk-samples/internal/sbx"
)

func main() {
	cli.Main(func(ctx context.Context) error {
		client, err := sbx.NewClient()
		if err != nil {
			return err
		}
		p := tea.NewProgram(ui.New(ctx, client, target()), tea.WithAltScreen(), tea.WithContext(ctx))
		_, err = p.Run()
		return err
	})
}

func target() string {
	switch {
	case os.Getenv("SBX_SOCKET") != "":
		return "local " + os.Getenv("SBX_SOCKET")
	case os.Getenv("SBX_LOCAL") != "":
		return "local daemon"
	case os.Getenv("DOCKER_API_BASE_URL") != "":
		return os.Getenv("DOCKER_API_BASE_URL")
	default:
		return "docker cloud"
	}
}
