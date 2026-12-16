# alwayson

alwayson is a Kubernetes Events controller that turns cluster Warnings into issues, remembers them in [x-ray](https://github.com/triageagent-dev/x-ray), and keeps a live view of the workspace.

It watches `events.k8s.io/v1` Events, matches them to services in an x-ray service map, opens issues, and asks Gemini (`gemini-decision-1` via the Decisions API) to confirm or adjust severity. A reflection loop reviews the workspace on a schedule and whenever issue status changes. The same process serves an MCP server and a read-only web UI: service graph, events, issues, usage, chat (Gemini 3 Flash), and voice (Gemini 3.8 Live). Per-model usage caps are enforced and persisted in x-ray memory.

Configuration is flags-only. Logs go through [zerolog](https://github.com/rs/zerolog).

## Requirements

- Go 1.27 or later
- A kubeconfig context that can reach the target cluster, or an in-cluster ServiceAccount
- For decisions, reflection, chat and voice: Gemini auth (`GEMINI_API_KEY` or application-default credentials)
- For ingest, memory and the service graph: a running [x-ray](https://github.com/triageagent-dev/x-ray) MCP server

## Build

```bash
make tidy
make build          # writes a trimmed, stripped bin/alwayson
make test
make vet
```

`make build` uses `-trimpath -ldflags="-s -w"` so the binary is about a third smaller, with no change in behaviour. To keep symbols: `make build LDFLAGS='-X github.com/triageagent-dev/alwayson/internal/version.Version=dev'`.

Run `./bin/alwayson`, not `cmd/alwayson/alwayson` (that path is a stale local binary and is not built by `make`).

## Quick start

Watch Events with Gemini decisions, x-ray memory, reflection, MCP and the UI:

```bash
./bin/alwayson \
  --gemini \
  --mcp-listen :8091 \
  --mcp-server=xray=http://127.0.0.1:8084 \
  --xray-map=trial-triage-services \
  --log-level debug
```

- UI: `http://localhost:8091/`
- MCP: `http://localhost:8091/mcp`
- Optional caps: `--model-limit 'gemini-3.8-flash=rpm:10,rpd:500'`

`--kubeconfig` defaults to `$KUBECONFIG` or `~/.kube/config`. `--context` defaults to the current context. SIGINT and SIGTERM stop the informer cleanly.

The reflection system prompt lives in the x-ray `session` map (`memory_key=prompt:reflection-system-prompt`). Seed it once with `--reflection-prompt-seed=docs/reflection-system-prompt.md` if it is missing. Chat and voice use `prompt:chat-system-prompt` the same way (`--chat-prompt-seed=docs/chat-system-prompt.md`).

Do not point this agent at a production cluster unless you explicitly mean to.

## Docs and skills

- [docs/always-on.html](docs/always-on.html) — how this agent was built, as a slide-style chat replay (open in a browser)
- [docs/flags.md](docs/flags.md) — complete flag reference
- [docs/ui-conventions.md](docs/ui-conventions.md) — plain ES-module UI rules
- [docs/reflection-system-prompt.md](docs/reflection-system-prompt.md) and [docs/chat-system-prompt.md](docs/chat-system-prompt.md) — seed prompts
- [skills/](skills/) — how this agent was built, step by step, from the original prompts

## Layout

```
cmd/alwayson/          entrypoint, flags, signal handling
internal/controller/   SharedInformerFactory + Event handlers, dedup
internal/analyzer/     ingest, decision loop, announcer, rule gate
internal/issue/        in-memory issue store and severity clamp
internal/reflection/   reflection loop, schedule, issue-change hook
internal/rules/        temporary event rules created by reflection
internal/xray/         x-ray MCP client (search, remember, recall)
internal/gemini/       Gemini client (Decisions API + GenerateContent)
internal/llm/          per-call timeouts and retries for reflection/chat
internal/mcp/          upstream MCP client and alwayson MCP server
internal/observe/      event buffer and service cache
internal/usage/        per-model usage caps, persisted to x-ray
internal/ui/           embedded web UI, chat, and voice proxy
internal/config/       flag definitions
docs/                  flags, prompts, UI conventions
skills/                step-by-step build guide
```

## Docker

```bash
make docker
docker run --rm -v "$HOME/.kube/config":/kube/config:ro alwayson \
  --kubeconfig=/kube/config --context=your-context
```

### MAX-02: interactive AX task management

The text chat can list and describe AX tasks and propose suspension or resumption.
The operator must click the confirmation button for each proposed operation.
The feature is off by default.

| Flag | Purpose |
| --- | --- |
| `--max-ax-enabled` | Enable the text chat AX tools. |
| `--max-ax-endpoint` | Internal gRPC address, default `ax-server.ax-system.svc.cluster.local:8080`. |
| `--max-ax-allowed` | Comma-separated mutation identities. Only `default/sample-835359` is eligible. Empty denies all mutations. |

Example requests are “List AX tasks in default”, “Describe default/sample-835359”,
and “Suspend default/sample-835359”. Confirm the operation in the chat to execute it.
Use “Resume default/sample-835359” to request resumption.

The tools are `list_ax_tasks`, `get_ax_task`, `suspend_ax_task` and
`resume_ax_task`. Mutation proposals expire after two minutes and can be used once.
AlwaysOn and alwayson-diagnostic cannot be mutated. AX status is read again after
an operation. A timeout can leave the outcome unverified. Check AX Studio before
retrying an unverified operation.

Enable these flags only on the regular Deployment. Reflection, voice and external
MCP clients do not receive the AX tools. The AX endpoint uses plaintext gRPC on
the existing internal network. AX does not authenticate callers, so keep its
network policy and sandbox isolation intact. The chat UI assumes trusted local
access. Same-origin confirmation protects browser requests against cross-site
submission and does not provide user authentication.

The client uses AX v0.4.0-rc.2 generated types. Task status can be unknown when
AX cannot read the underlying actor. Lifecycle calls may take several minutes.

Browser sessions use a server-signed, HttpOnly, SameSite=Strict cookie. AX
confirmation tokens are bound to the session that requested them and expire
after two minutes. Secure cookies are required except for loopback HTTP lab
access. Sessions expire on server restart. Browser session isolation does not
provide authenticated user authorization. Keep the UI on a trusted network.

See [scheduled cluster reports](docs/scheduled-cluster-reports.md) for the in-memory scheduler and its limitations.
