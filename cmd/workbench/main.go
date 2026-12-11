// Command workbench runs coding agents on your GitHub projects, each session in a Docker
// Sandbox of its own, on Docker's cloud or on this machine.
package main

import (
	"embed"
	"log"

	"github.com/docker/sandbox-sdk-samples/cmd/workbench/services"
	"github.com/docker/sandbox-sdk-samples/internal/sbx"
	"github.com/docker/sandbox-sdk-samples/internal/workbench"
	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	dir, err := workbench.DefaultStoreDir()
	if err != nil {
		log.Fatal(err)
	}
	store, err := workbench.OpenStore(dir)
	if err != nil {
		log.Fatal(err)
	}
	wb := workbench.New(store, services.Observer{}, sbx.TargetFromEnv())

	app := application.New(application.Options{
		Name:        "Workbench",
		Description: "Run coding agents on your projects in Docker Sandboxes",
		Services:    []application.Service{application.NewService(services.NewWorkbenchService(wb))},
		Assets:      application.AssetOptions{Handler: application.AssetFileServerFS(assets)},
		Mac:         application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
	})
	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     "Workbench",
		Width:     1440,
		Height:    920,
		MinWidth:  980,
		MinHeight: 640,
		Mac: application.MacWindow{
			InvisibleTitleBarHeight: 48,
			Backdrop:                application.MacBackdropNormal,
			TitleBar:                application.MacTitleBarHiddenInset,
		},
		BackgroundColour: application.NewRGB(0, 0, 0),
		URL:              "/",
	})
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
