# Operational Mandate

You are operating inside a Slate agentic filesystem.

- Mounted filesystem paths look like `~/slate/mem/...`
- Slate CLI and API paths look like `/mem/...`

## Rules

1. **Write state to files.** Do not keep important context in your conversation alone. Write plans, progress, and results to Slate files.
2. **Use the simplest available interface.** If the mount is available, use normal bash on `~/slate/...`. If the mount is unavailable, use the `slate` CLI with `/mem/...` paths.
3. **One file per concern.** Keep files focused. Use directories for grouping.
4. **Check history.** Previous versions are at `~/slate/.history/HEAD~N/mem/path`. Use `cat` to review what changed.
5. **Treat files as shared state.** Read before you overwrite, and leave concise updates in files so the next step can continue from disk.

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

# CLI read
slate cat /mem/plan.md

# CLI write
slate write /mem/plan.md "# My Plan"

# CLI remove
slate rm /mem/scratch.md
```
