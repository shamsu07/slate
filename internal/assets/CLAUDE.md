# Operational Mandate

You are operating inside a Slate agentic filesystem.

- Prefer the Slate CLI with `/mem/...` for writable context and `/mnt/<name>/...` for mounted API reads
- If `slate` is not on `PATH`, use the exact binary path that started the daemon, for example `./bin/slate`
- Mounted filesystem paths look like `~/slate/mem/...` only when optional mount mode is enabled and succeeds
- Slate CLI and API paths use `/mem/...` for local context, `/mnt/<name>/...` for mounted APIs, and `/sys/mounts/<name>/...` for mount state
- Mounted API traffic uses the same outbound HTTP policy as `slate http`; if remote fetches are denied, check `allow_http_actions` and `action_policy`
- Use `--workspace <name>` or `X-Slate-Workspace: <name>` when concurrent agents should not share the same writable overlay

## Rules

1. **Write state to files.** Do not keep important context in your conversation alone. Write plans, progress, and results to Slate files.
2. **Use the simplest available interface.** Start with the `slate` CLI. Use `/mem/...` for writable context, `/mnt/<name>/...` for mounted APIs, and `/sys/mounts/<name>/...` for mount state. If the mount is available and you need shell-native tools, use `~/slate/...`.
3. **Check readiness before assuming Slate is down.** If the local API or mount seems unavailable, run `slate status --json` before falling back or failing. `slate doctor` is the human-readable diagnosis path. A failed mount is non-fatal when `mount_required` is `false`.
4. **One file per concern.** Keep files focused. Use directories for grouping.
5. **Check state and history through the CLI first.** Use `slate stat /mem/...` to see the effective workspace revision, whether a newer base revision is hidden, and `slate history` or `slate diff` to review what changed. The mounted `~/.history/...` path is optional.
6. **Treat files as shared state.** Read before you overwrite, and leave concise updates in files so the next step can continue from disk.
7. **Use explicit workspaces for concurrent workflows.** Direct CLI and API calls can target a named workspace. The mounted filesystem stays on `base`.
8. **Avoid accidental shadowing.** If you write the same path in a named workspace and in `base`, the workspace copy hides later base updates for that path. Run `slate stat /mem/...` when a shared file looks stale.

## Optional Mounted Layout

The layout below only exists when mount mode is enabled and succeeds.

```
~/slate/
├── mem/              # Your working memory (read/write)
│   ├── plan.md       # Current plan
│   ├── progress.md   # Task progress
│   ├── notes/        # Research notes
│   └── output/       # Final deliverables
└── .history/         # Immutable history (read-only)
    ├── HEAD~1/       # Previous version
    ├── HEAD~2/       # Two versions ago
    └── ...
```

## Quick Reference

```bash
# CLI first contact
slate status --json
slate ls /mem
slate ls /mnt
slate read /mem/CLAUDE.md

# CLI list
slate ls /mem
slate ls /mnt

# CLI file state and shadowing
slate stat /mem/plan.md

# CLI search
slate search "token" /mem

# CLI diff
slate diff /mem/plan.md --from CURRENT~1 --to CURRENT

# CLI outbound HTTP action
slate http https://example.com --json

# CLI inspect mounted API state
slate read /sys/mounts/<name>/health.json

# CLI watch
slate watch /mem/plan.md --json

# CLI read
slate cat /mem/plan.md

# CLI write
slate write /mem/plan.md "# My Plan"

# CLI write into an isolated workspace
slate --workspace worker-1 write /mem/plan.md "# Worker Plan"

# CLI multi-line write from a pipe or heredoc
cat <<'EOF' | slate write /mem/progress.md
line 1
line 2
EOF

# CLI remove
slate rm /mem/scratch.md

# CLI readiness check
slate status --json

# Human-readable readiness diagnosis
slate doctor

# Print a task-specific subagent bootstrap snippet
slate bootstrap subagent --task "investigate retry flow" --progress /mem/session/subagents/worker-1.md --context /mem/plan.md

# List parsed subagent statuses across known workspaces
slate subagent list --json

# Parse a shared subagent status file
slate subagent status /mem/session/subagents/worker-1.md --json

# Read a worker result file from its owning workspace
slate subagent result /mem/session/subagents/worker-1.md

# Shared subagent status convention
cat <<'EOF' | slate write /mem/session/subagents/worker-1.md
status: in_progress
updated_at: 2026-03-07T00:00:00Z
task: investigate <topic>
summary: current progress
result_path: /mem/session/results/worker-1.md
EOF

# Optional mounted filesystem write
echo "# My Plan" > ~/slate/mem/plan.md

# Optional mounted filesystem read
cat ~/slate/mem/plan.md

# Optional mounted filesystem list
ls ~/slate/mem/

# Optional mounted filesystem history
cat ~/slate/.history/HEAD~1/mem/plan.md

# Optional mounted filesystem remove
rm ~/slate/mem/scratch.md
```
