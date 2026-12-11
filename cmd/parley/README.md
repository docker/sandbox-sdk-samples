# Parley

Claude and Codex in a conversation, each in a sandbox of its own. Built with Wails 3 (Go + React/TypeScript).

```sh
wails3 dev      # live reload
wails3 build    # bin/Parley
```

It authenticates like every program in this repository, with the variables in the [root README](../../README.md#environment). The agents use the account's default secrets for `anthropic` and `openai`, bound automatically when their sandboxes are created: set them with `sbx secret set` (or Sandbox Studio's Secrets page). Both sandboxes are created when the app starts and deleted when it quits.

## How it is put together

```
main.go                  window; hands the service the app's events and save dialog
services/parley.go       provisions both agents, runs one conversation at a time, forwards its
                         events to the frontend (only the current conversation's), workspace reads
../../internal/parley/   the conversation itself, with no UI:
  agent.go               an agent in its sandbox: Session.Prompt with stdin closed, activity feed
  scenario.go            scenarios and the prompt of each turn
  conversation.go        turns, pause/resume/stop, interjections, mirroring, ending on agreement
frontend/src/
  store.ts               what Go pushes: agents, messages, state, each agent's activity
  components/            Setup, Conversation, AgentPanel
```

Each turn, the speaker gets one prompt with its role, the rules, and the conversation so far: the kits' prompt command answers without memory of the previous call, so the transcript is the memory. In a shared workspace, after each turn the speaker's `/home/agent/workspace` is streamed over the other's with `remote.MirrorDir`.

To test without a native window, build in server mode (`go build -tags server,production`), run it with `WAILS_SERVER_PORT=34116`, and open `http://localhost:34116` in a browser.
