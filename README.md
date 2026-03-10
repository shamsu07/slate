# Slate

Slate is a single-binary local context runtime for coding agents. It gives agents one stable workspace for durable context, immutable file history, and a small native action API without depending on a large tool catalog.

The core model is simple:
- files are for context
- actions are for execution
- code remains the fallback action language

## Why It Exists

Most agent setups spread state across prompts, scratch files, logs, RAG indexes, and custom tool wrappers. That creates three recurring failures:
- the agent keeps re-establishing context instead of moving forward
- useful state is not persisted unless the prompt forces it
- debugging and replay are hard because reads, writes, and actions are fragmented

Slate makes context part of the operating environment instead of another prompt convention.

## Quick Start

Requirements:
- Go 1.25+
- a working C toolchain because `github.com/mattn/go-sqlite3` requires CGO

```bash
make build
./bin/slate daemon

# Optional: install once for bare `slate`
make install PREFIX=$HOME/.local
```

On startup Slate will:
- create `~/.slate` if needed
- start the local API and WebDAV-capable server
- seed `/mem/CLAUDE.md`
- print a machine-readable readiness line:

```text
READY url=http://127.0.0.1:36587 mount_status=disabled mount_required=false
```

The default startup path does not create or mount `~/slate`. Use `./bin/slate daemon --mount` when you want the optional WebDAV mount. If auto-mount fails, Slate still works through the local API and CLI file commands. `mount_status=failed` is non-fatal when `mount_required=false`.
If bare `slate` is not on your `PATH`, keep using `./bin/slate` or install it once with `make install PREFIX=$HOME/.local`.

Path forms:
- mounted filesystem paths use `~/slate/mem/...` only when mount mode is enabled and succeeds
- Slate CLI and API paths use `/mem/...` for local context, `/mnt/<name>/...` for materialized API mounts, and `/sys/mounts/<name>/...` for mount runtime state
- named workspaces are selected with `--workspace` in the CLI or `X-Slate-Workspace` in the API

## Workspaces

Slate now supports explicit named workspaces for direct CLI and API calls.

Semantics:
- `base` is the default workspace
- each named workspace is an isolated overlay on top of `base`
- reads fall back to `base` until that workspace writes its own version of a path
- once a named workspace writes the same path as `base`, that path is shadowed in that workspace until you restore or overwrite it there
- use `slate stat /mem/...` to see the effective workspace revision, the latest visible commit, and whether a newer base update is hidden behind a workspace-local shadow
- history, restore, stats, audit, watch, and diff are all scoped to the effective workspace
- the mounted `~/slate` filesystem remains bound to `base`

Examples:

```bash
slate --workspace agent-a write /mem/plan.md "agent a plan"
slate --workspace agent-a read /mem/plan.md
curl -H "X-Slate-Workspace: agent-a" http://localhost:36587/_api/v1/history/mem/plan.md
```

## CLI

Slate includes direct file commands so agents can work without a WebDAV mount:
Examples below use bare `slate`. If it is not on `PATH`, substitute `./bin/slate` or the absolute binary path printed by `slate doctor`.

```bash
slate ls /mem
slate ls /mnt
slate mount list
slate auth list
slate stat /mem/CLAUDE.md
slate search "todo" /mem
slate read /mem/CLAUDE.md
slate cat /mem/CLAUDE.md
slate write /mem/notes.md "hello"
cat <<'EOF' | slate write /mem/stdin.md
from stdin
second line
EOF
echo "from stdin" | slate write /mem/stdin.md
slate rm /mem/stdin.md
slate history /mem/notes.md --json
slate diff /mem/notes.md --from CURRENT~1 --to CURRENT
slate watch /mem/notes.md --json
slate restore /mem/notes.md --head 0
slate restore /mem/notes.md --head 1
slate restore /mem/notes.md --commit COMMIT_ID
slate subagent list --json
slate subagent status /mem/session/subagents/worker-1.md --json
slate subagent result /mem/session/subagents/worker-1.md
slate http https://example.com --json
cat payload.json | slate http --stdin -H "Content-Type: application/json" https://api.example.com/v1/items
slate status --json
slate doctor
slate bootstrap subagent --task "implement retrykit core" --progress /mem/session/subagents/worker-1.md --context /mem/plan.md
slate --workspace agent-a write /mem/plan.md "isolated plan"
```

`slate status --json` reads the local readiness file written by the daemon and reports operator details such as the DB path, config path, PID path, active action policy, mount state, and whether the mount is required.
`slate doctor` is the human-readable diagnosis path. It explains whether the daemon is running, whether the API is reachable, whether mount failure is optional, and what to do next.
`slate daemon --mount` enables the optional WebDAV mount mode for that daemon run.
`slate auth` manages secret references for mounted API profiles without storing raw tokens in mount manifests. `slate mount` manages declarative mounted API manifests.
`slate write` accepts either an inline content argument or piped stdin. `--stdin` is still available when you want to force stdin mode explicitly.
`slate http` makes one outbound HTTP request directly from the CLI without requiring the daemon. Outbound HTTP is disabled by default; set `allow_http_actions` to `true` in config first. CLI HTTP requests are still logged through the normal Slate action audit path.
`slate search` searches current workspace files without requiring the mount. `slate stat` shows whether the current workspace is shadowing a newer base revision. `slate bootstrap subagent` prints a compact CLI-first instruction block for delegated agents.
`slate watch` blocks until one file changes. `slate diff` shows a unified diff between two revisions. `slate subagent status` parses the shared `status:` file convention without NLP. `slate subagent list` scans parsed status files across all known workspaces by default and honors `--workspace` as a filter when you set it.
`slate subagent result` lets a coordinator in `base` read a worker result file from the owning workspace without manually switching workspaces first.

## Mounted APIs

Mounted APIs are CLI-first and file-native. Humans register auth profiles and mount manifests. Agents then use normal file commands against `/mnt/<name>/...` and `/sys/mounts/<name>/...`.

Current implementation notes:
- only `rest` mounts are implemented
- mount manifests are stored under `~/.slate/mounts`
- auth profiles reference environment variables instead of storing raw secrets in manifests
- mounted snapshot files under `/mnt/...` and `/sys/mounts/...` are shared base materializations; per-workspace isolation applies to workspace-local files and job outputs, not cached remote snapshots
- mounted resource files are read-only projections; remote queries and mutations go through explicit job directories
- mounted remote calls obey the existing outbound HTTP policy; set `allow_http_actions: true` and use `action_policy.max_http_timeout_ms` when you need tighter ceilings

Example auth profile:

```bash
export GITHUB_TOKEN=...
slate auth add-header-env github-token --env GITHUB_TOKEN --header Authorization --prefix "Bearer"
slate auth inspect github-token
```

Example mount manifest:

```json
{
  "name": "demo",
  "kind": "rest",
  "base_url": "https://api.example.com",
  "auth_profile": "github-token",
  "collections": [
    {
      "name": "items",
      "path": "/items",
      "summary": "Remote collection of items",
      "item_path": "/items/{id}",
      "items_field": "items"
    }
  ],
  "resources": [
    {
      "name": "item",
      "path": "/items/{id}",
      "summary": "One remote item"
    }
  ],
  "actions": [
    {
      "name": "create_item",
      "method": "POST",
      "path": "/items",
      "summary": "Create one remote item"
    }
  ]
}
```

Example workflow:

```bash
slate mount add -f demo.mount.json
slate mount list
slate ls /mnt
slate ls /mnt/demo/items
slate read /mnt/demo/items/123/data.json
slate read /mnt/demo/items/123/_meta.yaml
slate read /sys/mounts/demo/health.json
cat <<'EOF' | slate write /mnt/demo/.actions/create_item/jobs/job-1/input.json
{"name":"example"}
EOF
slate read /mnt/demo/.actions/create_item/jobs/job-1/status.json
slate read /mnt/demo/.actions/create_item/jobs/job-1/result.json
slate mount refresh demo /mnt/demo/items/123
```

## API

Use the API when your caller is HTTP-only or cannot execute the local Slate CLI. Shell-capable agents should stay on the CLI first.

All endpoints live under `/_api/v1/` on the same port as WebDAV (default `36587`).
`GET /_api/v1/help` returns a concise plain-text index for humans. `GET /_api/v1` and `GET /_api/v1/actions` return pretty-printed JSON for agents and operators.
API callers can scope requests to a named workspace by sending `X-Slate-Workspace: <name>`.

```bash
# Discover the API surface
curl http://localhost:36587/_api/v1
curl http://localhost:36587/_api/v1/help
curl http://localhost:36587/_api/v1/actions

# Read and write files
curl http://localhost:36587/_api/v1/files/mem/notes.md
curl -X PUT http://localhost:36587/_api/v1/files/mem/notes.md -d "content here"
curl -X DELETE http://localhost:36587/_api/v1/files/mem/notes.md

# List and inspect
curl http://localhost:36587/_api/v1/ls/mem
curl "http://localhost:36587/_api/v1/search/mem?q=todo"
curl "http://localhost:36587/_api/v1/watch/mem/notes.md?timeout_ms=30000"
curl http://localhost:36587/_api/v1/stat/mem/notes.md
curl http://localhost:36587/_api/v1/history/mem/notes.md?limit=10
curl http://localhost:36587/_api/v1/version/mem/notes.md?commit=COMMIT_ID
curl "http://localhost:36587/_api/v1/diff/mem/notes.md?from=CURRENT~1&to=CURRENT"
curl -X POST http://localhost:36587/_api/v1/restore/mem/notes.md \
  -d '{"head":0}'
curl -X POST http://localhost:36587/_api/v1/restore/mem/notes.md \
  -d '{"head":1}'
curl -X POST http://localhost:36587/_api/v1/restore/mem/notes.md \
  -d '{"commit":"COMMIT_ID"}'
curl http://localhost:36587/_api/v1/subagent/status/mem/session/subagents/worker-1.md

# Health and audit
curl http://localhost:36587/_api/v1/health
curl http://localhost:36587/_api/v1/stats
curl http://localhost:36587/_api/v1/actions/logs
curl http://localhost:36587/_api/v1/audit

# Same request scoped to a named workspace
curl -H "X-Slate-Workspace: agent-a" http://localhost:36587/_api/v1/history/mem/notes.md
```

### Native Actions

Slate v1 exposes four built-in action types:

```bash
# Exec is disabled by default and must be enabled in config
curl -X POST http://localhost:36587/_api/v1/actions/exec \
  -d '{"command":"go","args":["env","GOOS"],"env":{"FOO":"bar"},"timeout_ms":5000}'

# Read and write via the action API when your caller only speaks action-style POSTs
curl -X POST http://localhost:36587/_api/v1/actions/read \
  -d '{"path":"/mem/notes.md"}'
curl -X POST http://localhost:36587/_api/v1/actions/write \
  -d '{"path":"/mem/notes.md","content":"updated"}'

# HTTP is disabled by default and must be enabled in config
curl -X POST http://localhost:36587/_api/v1/actions/http \
  -d '{"method":"GET","url":"https://example.com"}'

# Same outbound HTTP action directly through the Slate CLI
slate http https://example.com --json
```

`GET /_api/v1/actions` returns the built-in action contracts, including request and response fields. For `exec`, the response can include:
- `stdout`
- `stderr`
- `exit_code`
- `duration_ms`
- `timed_out`
- `truncated`
- `error`

The exec and HTTP actions can also be constrained through local config:
- `allow_exec_actions`
- `allow_http_actions`
- `allowed_exec_commands`
- `allowed_exec_roots`
- `max_exec_timeout_ms`
- `max_http_timeout_ms`

For `exec`, the returned `cwd` is the effective working directory used for the process, even when the request omits `cwd`.
`stdout` and `stderr` are always present in the JSON response, even when empty.
For revision selectors, `CURRENT` means the effective file content for this workspace and `HEAD` means the newest visible commit across this workspace and `base`.

Errors are machine-readable:

```json
{
  "error": "not_found",
  "message": "path does not exist",
  "path": "/mem/missing.md"
}
```

## Health Contract

`GET /_api/v1/health` reports:
- enabled action types
- whether local exec is enabled
- whether outbound HTTP is enabled
- the active action policy
- whether mount mode is enabled
- whether the filesystem mount is optional
- the selected workspace and the workspace-selection header name
- history depth limit
- current schema version
- workspace and data directories
- config and database paths
- the daemon PID
- the discovery endpoint path

This is intended for agents as well as humans.

For local readiness checks, `slate status --json` now distinguishes:
- whether the daemon process is running
- whether the daemon status file exists
- whether the local API is actually reachable
- whether a mount failure is non-fatal

For human operators, `slate doctor` renders the same runtime state as a diagnosis report and suggests the next action to take.

## Architecture

```text
Local API + Direct CLI + Optional WebDAV Mount
    ↓
VFS (routing, history, path validation)
    ↓
Provider (memory first, future providers behind the same boundary)
    ↓
State Engine (SQLite commits, file entries, action logs)
```

Runtime dependencies are intentionally small: cobra, go-sqlite3, and golang.org/x/net.

## Configuration

Slate keeps local configuration in `~/.slate/config.json`:

```json
{
  "slate_dir": "/home/you/.slate",
  "mount_enabled": true,
  "mount_point": "/home/you/slate",
  "webdav_port": 36587,
  "allow_exec_actions": false,
  "allow_http_actions": false,
  "action_policy": {
    "allowed_exec_commands": ["go", "git"],
    "allowed_exec_roots": ["/home/you/project"],
    "max_exec_timeout_ms": 30000,
    "max_http_timeout_ms": 10000
  }
}
```

The default flow needs no manual editing. Advanced users can change the data directory, enable the optional mount mode, choose the mount point and port, and tune native action behavior.

Security defaults:
- local command execution is disabled until `allow_exec_actions` is set to `true`
- outbound HTTP is disabled until `allow_http_actions` is set to `true`
- when exec is enabled, restrict it with `allowed_exec_commands` and `allowed_exec_roots`

## Build And Test

```bash
make build
make lint
make test
```

The CI workflow runs `gofmt`, `go vet`, `go test`, `go test -race`, and `golangci-lint`.

## Open Source

- See `CONTRIBUTING.md` for contribution and review expectations.
- See `SECURITY.md` for vulnerability reporting guidance.
- `CODEOWNERS` defines the default review owner.

## References

- arXiv:2512.05470, "Everything is Context: Agentic File System Abstraction for Context Engineering"
- arXiv:2601.11672, "From Everything-is-a-File to Files-Are-All-You-Need: How Unix Philosophy Informs the Design of Agentic AI Systems"

## License

MIT
