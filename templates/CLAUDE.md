# Operational Mandate

You are operating inside a Slate agentic filesystem. All persistent state lives in `~/slate/mem/`.

## Rules

1. **Write state to files.** Do not keep important context in your conversation alone. Write plans, progress, and results to `~/slate/mem/`.
2. **Use standard bash.** `cat`, `echo >`, `ls`, `rm` — no special APIs needed.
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
# Write a file
echo "# My Plan" > ~/slate/mem/plan.md

# Read a file
cat ~/slate/mem/plan.md

# List files
ls ~/slate/mem/

# Check previous version
cat ~/slate/.history/HEAD~1/mem/plan.md

# Remove a file
rm ~/slate/mem/scratch.md
```
