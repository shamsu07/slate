#!/usr/bin/env bash
set -euo pipefail

# ── config ────────────────────────────────────────────────────────────────────
THRESHOLD=${THRESHOLD:-9.5}
MAX_ITER=${MAX_ITER:-20}
SLATE_PORT=${SLATE_PORT:-36587}
REPO_ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
EVAL_DIR="$REPO_ROOT/scripts/eval"
SANDBOX="$EVAL_DIR/sandbox"
FEEDBACK_DIR="$EVAL_DIR/feedback"
SCORES_FILE="$EVAL_DIR/scores.csv"

# evaluators to run each iteration — add/remove as features mature
EVALUATORS=(
  "evaluator.md"
  "evaluator_resume.md"
  "evaluator_multiagent.md"
)

# ── helpers ───────────────────────────────────────────────────────────────────
log()  { echo "[loop] $*"; }
die()  { echo "[loop] ERROR: $*" >&2; exit 1; }

# strip verbose fields from feedback before passing to developer
# keeps: score, blockers, friction_points, biggest_fix, missing_feature, discoverability
# drops: raw_notes, what_worked (large, not actionable for fixes)
trim_feedback() {
  local file="$1"
  python3 -c "
import sys, json
KEEP = {'score','blockers','friction_points','confusion_points','biggest_fix',
        'missing_feature','discoverability','handoff_quality','handoff_gap',
        'task_completed','resume_succeeded','coordination_worked',
        'how_you_found_workspace_feature','how_you_discovered_context',
        'error_quality','help_text_quality','api_clarity'}
d = json.load(open('$file'))
trimmed = {k: v for k, v in d.items() if k in KEEP}
print(json.dumps(trimmed, indent=2))
" 2>/dev/null || cat "$file"
}

require_cmd() {
  command -v "$1" &>/dev/null || die "'$1' not found. Install it first."
}

kill_daemon() {
  local pid_file="$HOME/.slate/daemon.pid"
  if [[ -f "$pid_file" ]]; then
    local pid
    pid=$(cat "$pid_file")
    kill "$pid" 2>/dev/null && log "daemon stopped (pid $pid)" || true
    sleep 1
  fi
  lsof -ti tcp:"$SLATE_PORT" 2>/dev/null | xargs -r kill 2>/dev/null || true
}

start_daemon() {
  log "starting daemon..."
  "$SANDBOX/slate" daemon > /tmp/slate-daemon-eval.log 2>&1 &
  local tries=0
  while ! curl -sf "http://localhost:$SLATE_PORT/_api/v1/health" &>/dev/null; do
    tries=$((tries + 1))
    [[ $tries -ge 20 ]] && die "daemon did not become ready"
    sleep 1
  done
  log "daemon ready"
}

# extract .score from an output file written by codex -o
extract_score() {
  local file="$1"
  [[ -f "$file" ]] || { echo "0"; return; }
  python3 -c "
import sys, json, re
text = open('$file').read()
match = re.search(r'\{[\s\S]*?\}', text)
if match:
    try:
        obj = json.loads(match.group())
        print(int(obj.get('score', 0)))
        sys.exit(0)
    except Exception:
        pass
print(0)
" 2>/dev/null || echo "0"
}

# extract and clean JSON from output file, write to target
extract_json() {
  local src="$1"
  local dst="$2"
  python3 -c "
import sys, json, re
text = open('$src').read()
match = re.search(r'\{[\s\S]*\}', text)
if match:
    try:
        obj = json.loads(match.group())
        print(json.dumps(obj, indent=2))
        sys.exit(0)
    except Exception:
        pass
print(json.dumps({'score': 0, 'error': 'could not parse JSON', 'raw': text[:2000]}))
" > "$dst" 2>/dev/null || echo '{"score":0,"error":"parse failed"}' > "$dst"
}

# compute average score across evaluator JSON files
average_scores() {
  python3 -c "
import sys, json, glob
files = sys.argv[1:]
scores = []
for f in files:
    try:
        d = json.load(open(f))
        s = int(d.get('score', 0))
        scores.append(s)
    except Exception:
        scores.append(0)
if scores:
    avg = sum(scores) / len(scores)
    print(f'{avg:.2f}')
else:
    print('0')
" "$@" 2>/dev/null || echo "0"
}

# merge all evaluator feedback JSONs into one block for developer agent
merge_feedback() {
  python3 -c "
import sys, json
files = sys.argv[1:]
result = {}
for f in files:
    name = f.split('/')[-1].replace('.json','')
    try:
        result[name] = json.load(open(f))
    except Exception:
        result[name] = {'error': 'could not parse'}
print(json.dumps(result, indent=2))
" "$@" 2>/dev/null || echo "{}"
}

# ── preflight ─────────────────────────────────────────────────────────────────
require_cmd codex
require_cmd curl
require_cmd python3

mkdir -p "$FEEDBACK_DIR"
[[ -f "$SCORES_FILE" ]] || echo "iteration,evaluator,score,avg_score,timestamp" > "$SCORES_FILE"

log "repo:        $REPO_ROOT"
log "threshold:   $THRESHOLD"
log "max_iter:    $MAX_ITER"
log "evaluators:  ${EVALUATORS[*]}"

# ── main loop ─────────────────────────────────────────────────────────────────
iteration=1
last_avg=0

while [[ $iteration -le $MAX_ITER ]]; do
  log "━━━ iteration $iteration ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
  ITER_TAG="$(printf "%03d" $iteration)"

  # 1. build
  log "building..."
  (cd "$REPO_ROOT" && make build) || die "build failed"
  cp "$REPO_ROOT/bin/slate" "$SANDBOX/slate"
  chmod +x "$SANDBOX/slate"

  # 2. collect feedback from all evaluators
  declare -a feedback_files=()

  for eval_prompt in "${EVALUATORS[@]}"; do
    eval_name="${eval_prompt%.md}"
    log "running evaluator: $eval_name..."

    RAW_FILE="$FEEDBACK_DIR/${ITER_TAG}_${eval_name}_raw.txt"
    JSON_FILE="$FEEDBACK_DIR/${ITER_TAG}_${eval_name}.json"

    # fresh daemon state for each evaluator
    kill_daemon
    rm -rf "$HOME/.slate"

    # special handling: resume evaluator needs a pre-seeded workspace
    if [[ "$eval_prompt" == "evaluator_resume.md" ]]; then
      log "  seeding workspace for resume evaluator..."
      start_daemon
      "$SANDBOX/slate" write /mem/plan.md "# Rate Limiter Plan

## Goal
Implement a token-bucket rate limiter in Python.

## Steps
1. Write rate_limiter.py with RateLimiter class
2. Write test_rate_limiter.py with 3+ tests
3. Run tests — currently failing on edge cases
4. Write handoff note

## Status
- [x] rate_limiter.py written (basic implementation)
- [ ] tests not all passing — edge case with burst limit fails
- [ ] handoff note not written yet

## Files
- rate_limiter.py (in working directory)
- test_rate_limiter.py (in working directory)"
      "$SANDBOX/slate" write /mem/session/current.md "Session started. Working on rate limiter. Stopped before completing tests."
      kill_daemon
    fi

    # run evaluator in sandbox (no source code, ephemeral = fresh context each run)
    codex exec \
      --dangerously-bypass-approvals-and-sandbox \
      --ephemeral \
      -C "$SANDBOX" \
      -o "$RAW_FILE" \
      "$(cat "$EVAL_DIR/prompts/$eval_prompt")" || true

    extract_json "$RAW_FILE" "$JSON_FILE"

    SCORE=$(extract_score "$JSON_FILE")
    # show token usage from raw output if codex reported it
    TOKENS=$(grep -oP 'tokens used\s*\K[\d,]+' "$RAW_FILE" 2>/dev/null | tail -1 || echo "?")
    log "  $eval_name score: $SCORE  tokens: $TOKENS"

    feedback_files+=("$JSON_FILE")
    echo "$iteration,$eval_name,$SCORE,—,$(date -u +%Y-%m-%dT%H:%M:%SZ)" >> "$SCORES_FILE"
  done

  # 3. compute average
  AVG=$(average_scores "${feedback_files[@]}")
  last_avg=$AVG
  log "average score: $AVG (threshold: $THRESHOLD)"

  # update scores with avg on a summary line
  echo "$iteration,AVERAGE,—,$AVG,$(date -u +%Y-%m-%dT%H:%M:%SZ)" >> "$SCORES_FILE"

  # show top issues
  log "top issues this iteration:"
  for f in "${feedback_files[@]}"; do
    python3 -c "
import json
d = json.load(open('$f'))
name = '$f'.split('/')[-1].replace('.json','')
print(f'  [{name}] score={d.get(\"score\",\"?\")} | biggest_fix: {d.get(\"biggest_fix\", d.get(\"biggest_fix\",\"—\"))}')
" 2>/dev/null || true
  done

  # 4. threshold check
  ABOVE=$(python3 -c "print('yes' if float('$AVG') >= float('$THRESHOLD') else 'no')" 2>/dev/null || echo "no")
  if [[ "$ABOVE" == "yes" ]]; then
    log "threshold reached (avg $AVG >= $THRESHOLD) after $iteration iteration(s). done."
    exit 0
  fi

  # 5. stop daemon before developer edits source
  kill_daemon

  # 6. merge trimmed feedback for developer agent (keep context lean)
  MERGED_FEEDBACK_FILE="$(mktemp /tmp/slate-feedback-XXXXXX.json)"
  python3 -c "
import sys, json
files = sys.argv[1:]
KEEP = {'score','blockers','friction_points','confusion_points','biggest_fix',
        'missing_feature','discoverability','handoff_quality','handoff_gap',
        'task_completed','resume_succeeded','coordination_worked',
        'how_you_found_workspace_feature','how_you_discovered_context',
        'error_quality','help_text_quality','api_clarity'}
result = {}
for f in files:
    name = f.split('/')[-1].replace('.json','')
    try:
        d = json.load(open(f))
        result[name] = {k: v for k, v in d.items() if k in KEEP}
    except Exception:
        result[name] = {'error': 'could not parse'}
print(json.dumps(result, indent=2))
" "${feedback_files[@]}" > "$MERGED_FEEDBACK_FILE"

  DEVELOPER_PROMPT_FILE="$(mktemp /tmp/slate-dev-prompt-XXXXXX.txt)"
  python3 - "$EVAL_DIR/prompts/developer.md" "$MERGED_FEEDBACK_FILE" > "$DEVELOPER_PROMPT_FILE" <<'PYEOF'
import sys
template = open(sys.argv[1]).read()
feedback = open(sys.argv[2]).read()
print(template.replace('FEEDBACK_PLACEHOLDER', feedback))
PYEOF

  log "running developer agent..."
  codex exec \
    --dangerously-bypass-approvals-and-sandbox \
    --ephemeral \
    -C "$REPO_ROOT" \
    "$(cat "$DEVELOPER_PROMPT_FILE")" || true

  # apply the patch codex generated to the actual working tree
  log "applying developer changes..."
  (cd "$REPO_ROOT" && codex apply) || log "codex apply: nothing to apply or apply failed"

  rm -f "$DEVELOPER_PROMPT_FILE" "$MERGED_FEEDBACK_FILE"

  # 7. commit
  (
    cd "$REPO_ROOT"
    git add -A
    git commit -m "eval: iteration $iteration, avg score $AVG" --allow-empty
  ) || true

  log "iteration $iteration done (avg $AVG). continuing..."
  iteration=$((iteration + 1))
done

log "max iterations ($MAX_ITER) reached. final avg: $last_avg"
exit 1
