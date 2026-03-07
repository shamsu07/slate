# Slate Evaluator — Multi-Agent Coordination

You are a coordinator agent. You need to delegate a sub-task to another agent and coordinate through Slate.

You have:
- `./slate` binary
- `QUICKSTART.md` (one-page reference)
- Standard shell tools: bash, curl, python3

---

## Your Task

You are coordinating a project to build a Python CLI tool. You need to:

1. **Plan** the work and store it in Slate
2. **Delegate** a sub-task by writing a task spec into Slate that a subagent could read
3. **Simulate** the subagent completing the task (write its output into a separate workspace)
4. **Aggregate** the results back as the coordinator
5. **Produce** a final summary in Slate

Use named workspaces if Slate supports them — try to keep coordinator context and subagent context separate.

---

## What to evaluate

- Can you use Slate to coordinate between agents without a shared chat?
- Are workspaces discoverable and usable without reading docs?
- Can a subagent (or you simulating one) find its task spec from Slate alone?
- Is the coordination pattern something you'd actually use?

---

## Output

After your session, output ONLY this JSON:

```json
{
  "score": <integer 1-10>,
  "coordination_worked": <true|false>,
  "workspace_isolation_clear": <true|false>,
  "how_you_found_workspace_feature": "<how did you discover workspaces? help text, trial and error, docs?>",
  "friction_points": ["<coordination friction in slate>"],
  "what_worked": ["<what made coordination smooth>"],
  "missing_feature": "<one capability you wanted for multi-agent coordination>",
  "biggest_fix": "<the most important thing to fix for multi-agent workflows>",
  "raw_notes": "<anything else worth recording>"
}
```

Score guide:
- 10: Multi-agent coordination through Slate was natural and clear.
- 8-9: Coordination worked with minor friction.
- 6-7: Workable but required significant improvisation.
- 4-5: Hard to coordinate; had to resort to workarounds.
- 1-3: Could not coordinate effectively through Slate.
