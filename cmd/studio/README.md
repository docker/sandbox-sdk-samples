# Sandbox Studio

A desktop app for Docker Sandboxes, built with Wails 3 (Go + React/TypeScript).

```sh
wails3 dev      # live reload
wails3 build    # bin/SandboxStudio
```

It talks to **Docker Cloud** or to the **local sandbox daemon**, picked with the switch in the sidebar and remembered in `~/Library/Application Support/sandbox-studio/settings.json` (on the first launch, `SBX_LOCAL`/`SBX_SOCKET` select local). Cloud authenticates like every program in this repository, with the variables in the [root README](../../README.md#environment). The local daemon serves the API only with its settings `platform.allowExperimentalFeatures` and `feature.public-api` enabled before it starts; Studio says so when it is not. The Agent tab needs `ANTHROPIC_API_KEY` in the environment the app starts in.

## How it is put together

```
main.go                 window, menu, menu bar icon, native dialogs: the only file that knows Wails' app object
services/               one Wails service per domain; their exported methods are the frontend's API
  hub.go                the client of the backend in use, cached handles, the event emitter; Switch
                        changes backend and has each service drop what it held for the old one
  backend.go            Cloud | Local: probe before switching, explain failures, remember the choice
  sandboxes.go          list watcher (pushes sandboxes:changed), lifecycle, exec
  kits.go               kit preview with automatic credential binding
  terminals.go          ptysession over events (terminal:output / terminal:exit)
  files.go              browse, edit, upload/download via internal/remote
  processes.go          list, background start, incremental output, signals
  secrets.go            list, set default, create named, delete
  agent.go              internal/agent per sandbox, progress as agent:event
frontend/src/
  api.ts                generated bindings, typed events, the terminal output bus
  store.ts              state that outlives a component: terminals and chats keep running off-screen
  components/           one file per screen
```

The services hold no UI logic and use only the SDK and the shared `internal/` packages. The frontend talks to Go only through `api.ts`. After changing a service, run `wails3 generate bindings -clean=true -ts -i` (`wails3 build` and `wails3 dev` do it for you).

To test without a native window, build in server mode (`go build -tags server,production`), run it with `WAILS_SERVER_PORT=34115`, and open `http://localhost:34115` in a browser.
