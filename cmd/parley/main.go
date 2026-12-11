// Parley puts Claude and Codex in a conversation, each running in a sandbox
// of its own: a debate, a build in a shared workspace, a brainstorm, or
// anything you brief them on. You moderate.
//
//	cd cmd/parley && wails3 dev      # live reload
//	cd cmd/parley && wails3 build    # bin/Parley
package main

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/docker/sandbox-sdk-samples/cmd/parley/services"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	// The service exists before the app it emits through: the functions
	// below reach the app once it is built.
	var app *application.App
	parley := services.New(
		func(name string, data any) { app.Event.Emit(name, data) },
		func(title, filename string) (string, error) {
			return app.Dialog.SaveFileWithOptions(&application.SaveFileDialogOptions{
				Title: title, Filename: filename, CanCreateDirectories: true,
			}).PromptForSingleSelection()
		},
	)
	app = application.New(application.Options{
		Name:        "Parley",
		Description: "Claude and Codex, talking, each in a sandbox",
		Services:    []application.Service{application.NewService(parley)},
		Assets:      application.AssetOptions{Handler: application.AssetFileServerFS(assets)},
		Mac:         application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
	})
	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     "Parley",
		Width:     1440,
		Height:    900,
		MinWidth:  1100,
		MinHeight: 640,
		Mac: application.MacWindow{
			InvisibleTitleBarHeight: 44,
			Backdrop:                application.MacBackdropTranslucent,
			TitleBar:                application.MacTitleBarHiddenInset,
		},
		BackgroundColour: application.NewRGB(11, 13, 18),
		URL:              "/",
	})
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
