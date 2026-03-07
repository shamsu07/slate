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

```bash
make build
./bin/slate daemon
```

On startup Slate will:
- create `~/.slate` if needed
- create `~/slate` if needed
- start the local WebDAV and HTTP server
- seed `~/slate/mem/CLAUDE.md`
- print a machine-readable readiness line:

```text
READY url=http://127.0.0.1:36587 mount_point=/home/you/slate mount_status=mounted mount_required=false
```

If auto-mount fails, Slate still works through the local API and CLI file commands. `mount_status=failed` is non-fatal when `mount_required=false`.

Path forms:
- mounted filesystem paths use `~/slate/mem/...`
- Slate CLI and API paths use `/mem/...`

## CLI

Slate includes direct file commands so agents can work without a WebDAV mount:

```bash
slate ls /mem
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
slate restore /mem/notes.md --head 0
slate restore /mem/notes.md --head 1
slate restore /mem/notes.md --commit COMMIT_ID
slate status --json
slate bootstrap subagent --progress /mem/session/subagents/worker-1.md --context /mem/plan.md
```

`slate status --json` reads the local readiness file written by the daemon and reports operator details such as the DB path, config path, PID path, active action policy, mount state, and whether the mount is required.
`slate write` accepts either an inline content argument or piped stdin. `--stdin` is still available when you want to force stdin mode explicitly.
`slate search` searches current workspace files without requiring the mount. `slate bootstrap subagent` prints a compact instruction block for delegated agents.

## API

All endpoints live under `/_api/v1/` on the same port as WebDAV (default `36587`).
`GET /_api/v1/help` returns a concise plain-text index for humans. `GET /_api/v1` and `GET /_api/v1/actions` return pretty-printed JSON for agents and operators.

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
curl http://localhost:36587/_api/v1/stat/mem/notes.md
curl http://localhost:36587/_api/v1/history/mem/notes.md?limit=10
curl http://localhost:36587/_api/v1/version/mem/notes.md?commit=COMMIT_ID
curl -X POST http://localhost:36587/_api/v1/restore/mem/notes.md \
  -d '{"head":0}'
curl -X POST http://localhost:36587/_api/v1/restore/mem/notes.md \
  -d '{"head":1}'
curl -X POST http://localhost:36587/_api/v1/restore/mem/notes.md \
  -d '{"commit":"COMMIT_ID"}'

# Health and audit
curl http://localhost:36587/_api/v1/health
curl http://localhost:36587/_api/v1/stats
curl http://localhost:36587/_api/v1/actions/logs
curl http://localhost:36587/_api/v1/audit
```

### Native Actions

Slate v1 exposes four built-in action types:

```bash
# Exec a local command without a shell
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
- `allowed_exec_commands`
- `allowed_exec_roots`
- `max_exec_timeout_ms`
- `max_http_timeout_ms`

For `exec`, the returned `cwd` is the effective working directory used for the process, even when the request omits `cwd`.
`stdout` and `stderr` are always present in the JSON response, even when empty.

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
- whether outbound HTTP is enabled
- the active action policy
- whether the filesystem mount is optional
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

## Architecture

```text
WebDAV Mount + Local API + Direct CLI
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
  "mount_point": "/home/you/slate",
  "webdav_port": 36587,
  "allow_http_actions": false,
  "action_policy": {
    "allowed_exec_commands": ["go", "git"],
    "allowed_exec_roots": ["/home/you/project"],
    "max_exec_timeout_ms": 30000,
    "max_http_timeout_ms": 10000
  }
}
```

The default flow needs no manual editing. Advanced users can change the data directory, mount point, port, outbound HTTP behavior, and action policy limits.

## Build And Test

```bash
make build
make test
```

Requirements:
- Go 1.25+
- `CGO_ENABLED=1` for SQLite

## References

- arXiv:2512.05470, "Everything is Context: Agentic File System Abstraction for Context Engineering"
- arXiv:2601.11672, "From Everything-is-a-File to Files-Are-All-You-Need: How Unix Philosophy Informs the Design of Agentic AI Systems"

## License

MIT
