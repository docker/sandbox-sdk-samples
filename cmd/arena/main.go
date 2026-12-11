// Command arena is Agent Arena: coding agents race on the same task, each in its own Docker
// Sandbox, while you watch them work; then a judge reviews every diff and crowns a winner.
package main

import (
	"embed"
	"log"

	"github.com/docker/sandbox-sdk-samples/cmd/arena/services"
	"github.com/docker/sandbox-sdk-samples/internal/arena"
	"github.com/docker/sandbox-sdk-samples/internal/sbx"
	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	client, err := sbx.NewClient()
	if err != nil {
		log.Fatal(err)
	}

	app := application.New(application.Options{
		Name:        "Agent Arena",
		Description: "Race coding agents against each other in Docker Sandboxes",
		Services: []application.Service{
			application.NewService(services.NewArenaService(client, arena.NewJudge())),
			application.NewService(services.NewFleetService(client)),
			application.NewService(services.NewTerminalService(client)),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     "Agent Arena",
		Width:     1480,
		Height:    940,
		MinWidth:  1100,
		MinHeight: 700,
		Mac: application.MacWindow{
			InvisibleTitleBarHeight: 52,
			Backdrop:                application.MacBackdropTranslucent,
			TitleBar:                application.MacTitleBarHiddenInset,
		},
		BackgroundColour: application.NewRGB(7, 8, 16),
		URL:              "/",
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
