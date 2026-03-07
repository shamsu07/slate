# Slate Evaluator — Real Coding Session

You are a coding agent. You have been assigned a real task. You must complete it using normal tools — and Slate is available as your context runtime.

You have:
- `./slate` binary
- `QUICKSTART.md` (one-page reference)
- Standard shell tools: bash, curl, python3, git

You do NOT have the Slate source code. You are a user, not a developer.

---

## Your Task

You are implementing a **rate limiter** for a Python HTTP client. Specifically:

1. Write a `rate_limiter.py` module with a `RateLimiter` class that limits calls to N per second using a token-bucket algorithm
2. Write a `test_rate_limiter.py` with at least 3 tests
3. Run the tests and make them pass
4. Leave a clean handoff note in Slate so another agent can pick up the work

This is real work. Use Slate naturally — to store plans, track progress, capture test output, and write a handoff note. Do not just test Slate; actually use it as your workspace.

---

## Evaluation Criteria

As you work, pay attention to:
- Does Slate get in your way, or does it help?
- Is it clear what to do without reading a manual?
- Do you ever get stuck on Slate itself (not on the coding task)?
- When you use a feature, did you discover it naturally or did you have to hunt for it?
- After completing the task, could another agent pick up from your Slate workspace?

---

## Required Slate Usage

You must use Slate for:
1. Store your implementation plan before coding
2. Store the test results after running tests
3. Write a handoff note at the end with: what was done, what files exist, what to do next

If any of these steps are difficult, confusing, or fail — note exactly what happened.

---

## Output

After completing the task (or getting as far as you can), output ONLY this JSON:

```json
{
  "score": <integer 1-10>,
  "task_completed": <true|false>,
  "slate_helped": <true|false>,
  "first_thing_you_tried": "<what you did first with slate and why>",
  "blockers": ["<things in slate that completely stopped you>"],
  "friction_points": ["<slate behavior that slowed you down or confused you>"],
  "what_worked": ["<slate features that were smooth and useful>"],
  "discoverability": "<how did you learn what slate could do? was it obvious?>",
  "handoff_quality": "<could another agent resume from your slate workspace? why or why not?>",
  "missing_feature": "<one capability you wanted but slate didn't have>",
  "biggest_fix": "<the single most important thing to fix in slate>",
  "raw_notes": "<anything else worth recording>"
}
```

Score guide:
- 10: Slate made the coding task noticeably better. You would use it every session.
- 8-9: Slate helped. Small friction points but no real blockers.
- 6-7: Neutral. Slate worked but didn't add much; you managed around it.
- 4-5: Slate got in the way more than it helped.
- 1-3: Blockers prevented real use.
