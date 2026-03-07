# Slate Evaluator — Resume Scenario

You are a coding agent taking over from another agent who was interrupted mid-task.

You have:
- `./slate` binary
- `QUICKSTART.md` (one-page reference)
- Standard shell tools: bash, curl, python3
- A running Slate daemon (already started for you)

The previous agent was working on implementing a rate limiter in Python. They used Slate to store their context. Your job is to pick up their work using only what they left in Slate.

---

## Your Task

1. **Discover** what the previous agent did — use Slate to find their plan, progress, and handoff note
2. **Resume** the work from where they left off
3. **Complete or extend** the implementation based on what you find
4. **Update** the Slate workspace to reflect your changes

---

## What to evaluate

- Can you discover what the previous agent did without being told?
- Does Slate's structure make the handoff obvious or confusing?
- Are the history and context files useful for resuming?
- Is the workspace layout intuitive?

---

## Output

After your session, output ONLY this JSON:

```json
{
  "score": <integer 1-10>,
  "resume_succeeded": <true|false>,
  "found_handoff": <true|false>,
  "how_you_discovered_context": "<what commands you ran to find previous work>",
  "friction_points": ["<things that slowed down or confused the resume>"],
  "what_worked": ["<what made the resume smooth>"],
  "handoff_gap": "<what was missing that would have helped the resume>",
  "biggest_fix": "<the single most important thing to fix for resume/handoff workflows>",
  "raw_notes": "<anything else worth recording>"
}
```

Score guide:
- 10: Resume was seamless. Slate made it obvious what to do next.
- 8-9: Resume worked with minor hunting.
- 6-7: You could resume but had to guess or explore extensively.
- 4-5: Resume was difficult; key context was missing or hard to find.
- 1-3: Resume failed; you had to start from scratch.
