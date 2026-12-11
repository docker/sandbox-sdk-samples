# Docker Sandboxes SDK examples

Programs built on [`github.com/docker/sandbox-sdk/go`](https://github.com/docker/sandbox-sdk/tree/main/go), going from 100-line tools to a full terminal app and a native desktop app. Each sandbox is a disposable Linux microVM. Several of these programs combine the SDK with other libraries: Bubble Tea, xterm.js, MCP and Claude.

```sh
# Pick one. The local sandbox daemon, which needs no token:
export SBX_LOCAL=1

# Or the hosted API, with a Docker personal access token:
# export DOCKER_API_USERNAME=<your-docker-username>
# export DOCKER_API_PAT=<your-personal-access-token>

go run ./cmd/sbxdash
```

## Prerequisites

- Go 1.27.3 or later, as `go.mod` requires. The SDK has no tagged release, so `go.mod` pins a pseudo-version of its `main` branch.
- The `sbx` CLI, to run sandboxes on your machine and to sign in the local daemon: see [Install Docker Sandboxes](https://docs.docker.com/ai/sandboxes/install/).
- Authentication to the Docker Sandboxes API. For the hosted API, set `DOCKER_API_USERNAME` and `DOCKER_API_PAT` (a Docker personal access token), or `DOCKER_API_TOKEN`. To use the local sandbox daemon instead, set `SBX_LOCAL=1` or `SBX_SOCKET`; it needs no token. With none of these set, the programs exit with an error naming them. The [Environment](#environment) table lists every variable.

## The programs

### Small

| Program | What it does | Try |
|---|---|---|
| [`oneshot`](cmd/oneshot) | `docker run --rm` with a microVM underneath: runs one command in a fresh sandbox, streams output, pipes stdin in, passes the exit code through, deletes the sandbox. `-t` for an interactive TTY. | `seq 1 100 \| go run ./cmd/oneshot -- python3 -c 'import sys; print(sum(map(int, sys.stdin)))'` |
| [`nohup`](cmd/nohup) | Long jobs in sandboxes you can walk away from: close the laptop, come back tomorrow, read the logs. It keeps no local state: a job is a sandbox named `nohup-<name>` whose process is tagged `nohup`. Subcommands: `start`, `ls`, `logs` (`-f` to follow), `wait`, `kill`, `rm`. | `go run ./cmd/nohup start train -- python3 -c 'import time; [print(i, flush=True) or time.sleep(1) for i in range(600)]'` |
| [`kit-explain`](cmd/kit-explain) | Previews a kit composition (kits, capabilities, launch command) without creating anything, and says whether each credential a kit needs will be bound automatically to one of your default secrets. | `go run ./cmd/kit-explain docker.io/sbx/shell:latest docker.io/sbx/vibe-mixin:latest` |

### Medium

| Program | What it does | Try |
|---|---|---|
| [`playground`](cmd/playground) | An HTTP code runner with a web UI, like the Go playground. Each run gets a fresh microVM from a **warm pool** and is deleted afterwards. Runs have a timeout, an output cap (kills floods), a 429 limit on concurrent runs, and stdin. | `go run ./cmd/playground` then open http://localhost:8080 |
| [`webterm`](cmd/webterm) | A sandbox shell in the browser. Each tab gets its own sandbox, deleted when the tab closes, or use `-sandbox` to share one. | `go run ./cmd/webterm` then open http://localhost:8081 |
| [`mcp-server`](cmd/mcp-server) | An MCP server that gives any AI client (Claude Code, Claude Desktop, Cursor, …) disposable machines: `sandbox_create`, `bash`, `read_file`, `write_file`, `sandbox_list`, `sandbox_delete`. It deletes what it created when it exits. | `claude mcp add sandboxes -- go run github.com/docker/sandbox-sdk-samples/cmd/mcp-server` |
| [`agent`](cmd/agent) | A coding agent in about 300 lines: Claude decides, the sandbox runs. You can ship a project in and get the result back. Needs `ANTHROPIC_API_KEY`. | `go run ./cmd/agent -dir . -o ./after 'add tests and make them pass'` |

![mcp-server](./assets/mcp-server.png)

### Full app: `sbxdash`

[`sbxdash`](cmd/sbxdash) is a keyboard-driven terminal dashboard for your sandboxes, built with [Bubble Tea](https://github.com/charmbracelet/bubbletea). It lists your sandboxes with their status, kits and age, creates, starts, stops, renames and deletes them, opens a real shell in one, runs commands and background jobs, and lists and follows a sandbox's processes. Press `?` for the keys.

### Desktop app: Sandbox Studio

[`cmd/studio`](cmd/studio) is a native desktop app built with [Wails 3](https://v3.wails.io) and React. It has a live sandbox sidebar, a create dialog that previews the kit composition as you type (including which credentials will be bound automatically), and these tabs per sandbox: Overview, Terminal, Files, Processes and Agent.

### Desktop app: Parley

[`cmd/parley`](cmd/parley) puts **Claude and Codex in a conversation**, each running in a sandbox of its own (the `sbx/claude` and `sbx/codex` kits), driven by the kits' session commands (`Sandbox.KitCommands`).

### Desktop app: Agent Arena

[`cmd/arena`](cmd/arena) **races coding agents against each other**. Pick a challenge and the contestants (Claude Opus, Sonnet or Haiku through Claude Code, Codex at default or high reasoning effort). Each one gets a sandbox of its own, created from its kit, with a GitHub repository cloned in by the `sbx/github-clone` kit if you name one.

![arena-1](./assets/arena-1.png)
![arena-2](./assets/arena-2.png)
![arena-3](./assets/arena-3.png)

### Desktop app: Workbench

[`cmd/workbench`](cmd/workbench) runs **Claude Code, Codex or Docker Agent on your GitHub projects**, each session in a sandbox of its own, and drives them through the [Agent Client Protocol](https://agentclientprotocol.com) (the `sbx/claude-acp` and `sbx/codex-acp` adapters, and `docker-agent serve acp`) over the SDK's attach streams.

![workbench-1](./assets/workbench-1.png)
![workbench-2](./assets/workbench-2.png)

### Web app: Sandbox Supply Co.

[`cmd/sandbox-store`](cmd/sandbox-store) is a storefront for Docker sandbox kits. Spend demo Whale Coins to buy a kit, launch it on the local daemon or in Docker Cloud, and connect to its terminal in the browser. The wallet and active runs persist across restarts.

![sandbox-store](./assets/sandbox-store.png)

## Environment

| Variable | Effect |
|---|---|
| `DOCKER_API_USERNAME` + `DOCKER_API_PAT` | Hosted API with a Docker personal access token (the usual way to sign in) |
| `DOCKER_API_TOKEN` | Hosted API with a fixed token; it wins when a personal access token is also set |
| `DOCKER_API_BASE_URL`, `DOCKER_HUB_LOGIN_URL` | Another hosted deployment |
| `SBX_LOCAL=1` / `SBX_SOCKET=<path>` | The local sandbox daemon, which needs no token (it must serve `/v0`) |
| `ARENA_JUDGE_MODEL` | The model Agent Arena's judge uses (default `claude-sonnet-5`) |
