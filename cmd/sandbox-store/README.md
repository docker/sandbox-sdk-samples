# Sandbox Supply Co.

A local storefront for the Docker Sandboxes Go SDK. Your wallet starts at **12,500 Whale Coins**. Buy a kit once, then use **Run Local** or **Run Cloud** to start a real sandbox. Cloud costs more Whale Coins per launch. Docker Cloud usage still follows the connected account's billing plan.

## Start the store

Run from the repository root with Go 1.27.3 or later and Node.js 22.12 or later. [Docker Sandboxes Go SDK](https://github.com/docker/sandbox-sdk/tree/main/go)

```sh
./cmd/sandbox-store/start.sh
```

Open [Sandbox Supply Co.](http://127.0.0.1:8042). The store binds to loopback and has no separate user account or browser login. Run one server per wallet file and use a separate wallet when switching deployments. From `cmd/sandbox-store`, `go run . -help` lists the port, catalog, frontend and state options.

### Open the store from outside a Docker Sandbox

Start the store inside the sandbox from the repository root with `./cmd/sandbox-store/start.sh -sandbox-port`. On the host machine, publish its port to host loopback, replacing `my-sandbox` with the name shown by `sbx ls`.

```sh
sbx port publish my-sandbox 127.0.0.1:8042:8042
```

Open [the store in your host browser](http://127.0.0.1:8042). Keep the sandbox running while using the storefront. [Docker Sandboxes port publishing](https://docs.docker.com/ai/sandboxes/workflows/development/)

## Connect the execution targets

| Target | Setup |
| --- | --- |
| Local | Install Docker Sandboxes, sign in with `sbx login`, and run a daemon with the Runtime backend and `/v0` enabled. Builds that gate the local API need `platform.allowExperimentalFeatures` and `feature.public-api` enabled before daemon startup. The SDK uses its default socket, or set `SANDBOXD_SOCKET` to an absolute socket path. |
| Cloud | Open **Settings** and choose a Docker API bearer token or a Docker username and personal access token. **Verify and save** checks the credentials and enables Cloud. Without saved credentials the server reads `DOCKER_API_TOKEN` if set, else `DOCKER_API_USERNAME` and `DOCKER_API_PAT`; the token wins when both are set. When none is set, Cloud stays disabled until you save credentials in Settings. With a custom HTTPS deployment set `DOCKER_API_BASE_URL` and, for PAT authentication, its `DOCKER_HUB_LOGIN_URL`. |

The store keeps credentials entered in Settings in a separate owner-readable file next to the wallet (`.store.json.cloud` by default). **Remove saved credentials** restores the server’s credential configuration. The store generates a whale username on the first launch. Rename it in **Settings**.

For a coding kit, configure its provider credentials in Docker Sandboxes for the target you use. The Go SDK automatically binds a matching default secret where that API capability is available. The Shell kit gives you a Bash session for a first launch without model credentials. [Docker Sandboxes installation](https://docs.docker.com/ai/sandboxes/install/) · [Local credentials](https://docs.docker.com/ai/sandboxes/configuration/credentials/) · [Cloud credentials](https://docs.docker.com/ai/sandboxes/cloud/credentials/)

## Launch and work

1. Choose **Buy kit**, then **Run Local** or **Run Cloud**. The store charges for the run when sandbox creation succeeds.
2. The workbench opens a PTY. Local runs use the sandbox's installed kit launcher and open Bash if the kit has no launcher. Cloud runs use the kit's declared command. Type and paste directly into the terminal to send prompts, run commands, or respond to agent approvals.
3. **Open Local** or **Open Cloud** returns to the existing sandbox without another charge and reconnects to the saved process. Replay is limited to output the runtime still retains. **New session** starts the kit command again after a process exits.
4. Choose **End run** and confirm to delete the sandbox. The kit stays in your collection. The wallet and run IDs are stored in `.store.json` so they survive a store restart. End runs before clearing that file.

## Catalog

[`catalog.json`](catalog.json) lists Docker Hub workload kits and their prices. The initial selection uses the published `sbx/claude`, `sbx/codex`, `sbx/opencode`, and `sbx/shell` kits. The catalog is loaded at startup and can take other kit OCI references. Keep a kit's ID while you have any active runs for it. [Docker Kits on Docker Hub](https://hub.docker.com/u/sbx)

The storefront uses Vue and xterm.js. The Docker wordmark is from the current Docker website. [Docker brand resources](https://www.docker.com/company/newsroom/media-resources/)

The kit cards use the Claude favicon, the Codex product mark distributed by LobeHub, and the OpenCode app icon. [Claude](https://claude.com/favicon.ico) · [Codex](https://github.com/lobehub/lobe-icons/blob/master/packages/static-svg/icons/codex-color.svg) · [OpenCode](https://github.com/anomalyco/opencode/blob/dev/packages/ui/src/assets/favicon/favicon-v3.svg)

## Checks

From the repository root, run the Go tests and build the frontend.

```sh
go test -race ./cmd/sandbox-store
(cd cmd/sandbox-store/web && npm ci && npm run build)
```

The Go tests use a mock sandbox daemon and run without a Docker Cloud account.
