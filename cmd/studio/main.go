// Sandbox Studio is a desktop app for Docker Sandboxes: see every sandbox
// live, create them from kits, open terminals, browse and edit files, watch
// processes, manage secrets, and let Claude work inside a sandbox. Its window
// hides on close; the menu bar icon brings it back or quits.
//
//	cd cmd/studio && wails3 dev      # live reload
//	cd cmd/studio && wails3 build    # bin/SandboxStudio
package main

import (
	"embed"
	"fmt"
	"log"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/icons"

	"github.com/docker/sandbox-sdk-samples/cmd/studio/services"
)

//go:embed all:frontend/dist
var assets embed.FS

// Menu commands the frontend acts on.
const (
	EventCommand   = "app:command"
	CommandNew     = "new-sandbox"
	CommandSecrets = "show-secrets"
)

func init() { application.RegisterEvent[string](EventCommand) }

func main() {
	// Start on the backend chosen last time. One that cannot be reached is
	// no reason to quit: the sidebar says what is wrong and offers the other.
	hub, initErr := services.NewHub(services.InitialTarget())
	// The tray and the dialogs need the application, which needs the
	// services: they get it once it exists.
	tray := &tray{}
	dlg := &dialogs{}

	app := application.New(application.Options{
		Name:        "Sandbox Studio",
		Description: "A desktop app for Docker Sandboxes",
		Services: []application.Service{
			application.NewService(services.NewBackendService(hub, initErr)),
			application.NewService(services.NewSandboxService(hub, tray.update)),
			application.NewService(services.NewKitService(hub)),
			application.NewService(services.NewTerminalService(hub)),
			application.NewService(services.NewFileService(hub, dlg)),
			application.NewService(services.NewProcessService(hub)),
			application.NewService(services.NewSecretService(hub)),
			application.NewService(services.NewAgentService(hub)),
		},
		Assets: application.AssetOptions{Handler: application.AssetFileServerFS(assets)},
		Mac:    application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: false},
	})
	hub.SetEmitter(app.Event)
	dlg.app = app

	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     "Sandbox Studio",
		Width:     1280,
		Height:    820,
		MinWidth:  900,
		MinHeight: 560,
		Mac: application.MacWindow{
			InvisibleTitleBarHeight: 44,
			Backdrop:                application.MacBackdropTranslucent,
			TitleBar:                application.MacTitleBarHiddenInset,
		},
		BackgroundColour: application.NewRGB(13, 17, 23),
		URL:              "/",
	})
	// Closing the window keeps the app in the menu bar: terminals and agent
	// runs go on.
	window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		window.Hide()
		e.Cancel()
	})
	show := func() {
		window.Show()
		window.Focus()
	}

	app.Menu.Set(appMenu(app, show))
	tray.init(app, show)

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

func appMenu(app *application.App, show func()) *application.Menu {
	menu := application.NewMenu()
	menu.AddRole(application.AppMenu)
	sb := menu.AddSubmenu("Sandbox")
	sb.Add("New Sandbox…").SetAccelerator("CmdOrCtrl+N").OnClick(func(*application.Context) {
		show()
		app.Event.Emit(EventCommand, CommandNew)
	})
	sb.Add("Secrets").SetAccelerator("CmdOrCtrl+Shift+S").OnClick(func(*application.Context) {
		show()
		app.Event.Emit(EventCommand, CommandSecrets)
	})
	menu.AddRole(application.EditMenu) // copy and paste in the webview need it
	menu.AddRole(application.WindowMenu)
	return menu
}

// tray is the menu bar icon: the number of running sandboxes, and a menu to
// jump to one.
type tray struct {
	mu   sync.Mutex
	app  *application.App
	show func()
	icon *application.SystemTray
}

func (t *tray) init(app *application.App, show func()) {
	t.mu.Lock()
	t.app, t.show, t.icon = app, show, app.SystemTray.New()
	t.icon.SetTemplateIcon(icons.SystrayMacTemplate)
	t.mu.Unlock()
	t.update(nil)
}

func (t *tray) update(list []services.SandboxSummary) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.icon == nil {
		return
	}
	menu := application.NewMenu()
	menu.Add("Open Sandbox Studio").OnClick(func(*application.Context) { t.show() })
	menu.AddSeparator()
	running := 0
	for _, s := range list {
		if s.Status != "running" {
			continue
		}
		running++
		id := s.ID
		menu.Add("● " + s.Name).OnClick(func(*application.Context) {
			t.show()
			t.app.Event.Emit(services.EventNavigate, services.Navigate{SandboxID: id})
		})
	}
	if running == 0 {
		menu.Add("No running sandboxes").SetEnabled(false)
	}
	menu.AddSeparator()
	menu.Add("Quit").OnClick(func(*application.Context) { t.app.Quit() })
	t.icon.SetMenu(menu)
	t.icon.SetLabel(fmt.Sprint(running))
}

// dialogs adapts the native file pickers to what the file service needs.
type dialogs struct{ app *application.App }

func (d *dialogs) OpenFiles(title string) ([]string, error) {
	return d.app.Dialog.OpenFile().SetTitle(title).CanChooseFiles(true).CanChooseDirectories(true).PromptForMultipleSelection()
}

func (d *dialogs) OpenDirectory(title string) (string, error) {
	return d.app.Dialog.OpenFile().SetTitle(title).CanChooseFiles(false).CanChooseDirectories(true).CanCreateDirectories(true).PromptForSingleSelection()
}

func (d *dialogs) SaveFile(title, filename string) (string, error) {
	return d.app.Dialog.SaveFileWithOptions(&application.SaveFileDialogOptions{Title: title, Filename: filename, CanCreateDirectories: true}).PromptForSingleSelection()
}
