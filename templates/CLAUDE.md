# Operational Mandate

You are operating inside a Slate agentic filesystem.

- Mounted filesystem paths look like `~/slate/mem/...`
- Slate CLI and API paths look like `/mem/...`

## Rules

1. **Write state to files.** Do not keep important context in your conversation alone. Write plans, progress, and results to Slate files.
2. **Use the simplest available interface.** If the mount is available, use normal bash on `~/slate/...`. If the mount is unavailable, use the `slate` CLI with `/mem/...` paths.
3. **Check readiness before assuming Slate is down.** If the local API or mount seems unavailable, run `slate status --json` before falling back or failing. A failed mount is non-fatal when `mount_required` is `false`.
4. **One file per concern.** Keep files focused. Use directories for grouping.
5. **Check history.** Previous versions are at `~/slate/.history/HEAD~N/mem/path`. Use `cat` to review what changed.
6. **Treat files as shared state.** Read before you overwrite, and leave concise updates in files so the next step can continue from disk.

## Directory Layout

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
# Mounted filesystem write
echo "# My Plan" > ~/slate/mem/plan.md

# Mounted filesystem read
cat ~/slate/mem/plan.md

# Mounted filesystem list
ls ~/slate/mem/

# Mounted filesystem history
cat ~/slate/.history/HEAD~1/mem/plan.md

# Mounted filesystem remove
rm ~/slate/mem/scratch.md

# CLI list
slate ls /mem

# CLI search
slate search "token" /mem

# CLI read
slate cat /mem/plan.md

# CLI write
slate write /mem/plan.md "# My Plan"

# CLI multi-line write from a pipe or heredoc
cat <<'EOF' | slate write /mem/progress.md
line 1
line 2
EOF

# CLI remove
slate rm /mem/scratch.md

# CLI readiness check
slate status --json

# Print a subagent bootstrap snippet
slate bootstrap subagent --progress /mem/session/subagents/worker-1.md --context /mem/plan.md

# Shared subagent status convention
cat <<'EOF' | slate write /mem/session/subagents/worker-1.md
status: in_progress
updated_at: 2026-03-07T00:00:00Z
task: investigate <topic>
summary: current progress
result_path: /mem/session/results/worker-1.md
EOF
```
