#!/usr/bin/env python3
"""
Slate agent integration test.

Spins up the Slate daemon, drops a Claude coding agent into it with a real
task, and collects its brutal honest feedback about the experience.

Requirements:
  pip install anthropic
  ANTHROPIC_API_KEY set in environment

Usage:
  python scripts/agent_test.py
  python scripts/agent_test.py --task "investigate the history API"
  python scripts/agent_test.py --model claude-opus-4-6 --max-turns 20
"""

import argparse
import json
import os
import signal
import subprocess
import sys
import tempfile
import textwrap
import time
from pathlib import Path

import anthropic

SLATE_ROOT = Path(__file__).parent.parent
SLATE_BIN = SLATE_ROOT / "bin" / "slate"
SLATE_PORT = 36587
SLATE_API = f"http://127.0.0.1:{SLATE_PORT}/_api/v1"

# The task we give the agent — realistic, requires real reasoning + file ops
DEFAULT_TASK = textwrap.dedent("""\
    You are a coding agent dropped into a fresh Slate agentic filesystem.
    Your task is to do the following, in order:

    1. Check Slate readiness with `slate status --json`.
    2. List what's in your working memory with `slate ls /mem`.
    3. Read /mem/CLAUDE.md to understand your operating context.
    4. Write a plan to /mem/plan.md that covers three small improvements you'd
       make to a hypothetical Go REST API. Use the Slate CLI write command.
    5. Write a progress file to /mem/progress.md as you work. Update it at
       each step using the status: convention.
    6. Append each improvement as a section in /mem/output/improvements.md.
       For each one, run a quick sanity exec via the Slate action API:
         curl -s -X POST http://127.0.0.1:36587/_api/v1/actions/exec \\
           -H 'Content-Type: application/json' \\
           -d '{"command":"echo","args":["improvement N done"]}'
    7. Once done, review the history of /mem/plan.md with `slate history /mem/plan.md`.
    8. Show a diff of your progress file with:
         slate diff /mem/progress.md --from HEAD~1 --to HEAD
    9. Mark progress.md as status: complete.
    10. Write a second file /mem/feedback.md that contains your honest, brutal
        first-person experience using Slate as your working environment.
        Cover: what worked, what was confusing, what broke, what you wish
        existed, and what you'd change. Be specific. Don't be nice. Rate your
        overall experience 1–10 and explain why.
""")

SYSTEM_PROMPT = textwrap.dedent("""\
    You are a senior software engineer and coding agent. You have access to a
    bash tool. Use it to execute commands in the shell.

    You are operating inside a Slate agentic filesystem on this machine.
    The slate binary is on PATH. The daemon is already running.

    Slate path rules:
    - CLI and API paths use /mem/... (no tilde, no mount)
    - The mounted filesystem at ~/slate/... is optional and may not be active
    - Always use the slate CLI unless you need exec/http actions (use the API)

    Complete your task fully before stopping. Do not ask for confirmation.
    Think aloud in your replies but keep tool calls focused and efficient.
""")


# ---------------------------------------------------------------------------
# Build
# ---------------------------------------------------------------------------

def build_slate():
    print("[build] building slate binary...")
    result = subprocess.run(
        ["make", "build"],
        cwd=SLATE_ROOT,
        capture_output=True,
        text=True,
    )
    if result.returncode != 0:
        print(result.stdout)
        print(result.stderr)
        sys.exit(f"[build] make build failed (exit {result.returncode})")
    print("[build] ok")


# ---------------------------------------------------------------------------
# Daemon lifecycle
# ---------------------------------------------------------------------------

def start_daemon(slate_dir: str) -> subprocess.Popen:
    print(f"[daemon] starting slate daemon (data dir: {slate_dir})...")
    env = os.environ.copy()
    proc = subprocess.Popen(
        [str(SLATE_BIN), "--slate-dir", slate_dir, "daemon"],
        stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT,
        text=True,
        env=env,
    )
    # Wait for READY line (up to 10 s)
    deadline = time.time() + 10
    while time.time() < deadline:
        if proc.poll() is not None:
            sys.exit("[daemon] process exited before becoming ready")
        line = proc.stdout.readline()
        if line:
            print(f"[daemon] {line.rstrip()}")
        if "READY" in line:
            print("[daemon] ready")
            return proc
        time.sleep(0.05)
    proc.terminate()
    sys.exit("[daemon] timed out waiting for READY")


def stop_daemon(proc: subprocess.Popen):
    print("[daemon] stopping...")
    proc.send_signal(signal.SIGTERM)
    try:
        proc.wait(timeout=5)
    except subprocess.TimeoutExpired:
        proc.kill()
    print("[daemon] stopped")


# ---------------------------------------------------------------------------
# Health check
# ---------------------------------------------------------------------------

def wait_for_api(timeout: int = 10):
    import urllib.request
    deadline = time.time() + timeout
    while time.time() < deadline:
        try:
            with urllib.request.urlopen(f"{SLATE_API}/health", timeout=2) as r:
                if r.status == 200:
                    print("[api] reachable")
                    return
        except Exception:
            time.sleep(0.2)
    sys.exit("[api] health check timed out")


# ---------------------------------------------------------------------------
# Agent loop
# ---------------------------------------------------------------------------

BASH_TOOL = {
    "name": "bash",
    "description": (
        "Run a bash command. Use this for all slate CLI calls, curl API calls, "
        "and any shell operations you need."
    ),
    "input_schema": {
        "type": "object",
        "properties": {
            "command": {
                "type": "string",
                "description": "The bash command to run.",
            }
        },
        "required": ["command"],
    },
}


def run_bash(command: str, slate_dir: str) -> str:
    env = os.environ.copy()
    env["PATH"] = str(SLATE_BIN.parent) + ":" + env.get("PATH", "")
    env["SLATE_DIR"] = slate_dir

    result = subprocess.run(
        command,
        shell=True,
        capture_output=True,
        text=True,
        timeout=30,
        env=env,
        cwd=str(Path.home()),
    )
    output_parts = []
    if result.stdout:
        output_parts.append(result.stdout)
    if result.stderr:
        output_parts.append(f"[stderr]\n{result.stderr}")
    if result.returncode != 0:
        output_parts.append(f"[exit code: {result.returncode}]")
    return "\n".join(output_parts) if output_parts else "(no output)"


def run_agent(task: str, slate_dir: str, model: str, max_turns: int):
    api_key = os.environ.get("ANTHROPIC_API_KEY")
    if not api_key:
        sys.exit("ANTHROPIC_API_KEY not set")

    client = anthropic.Anthropic(api_key=api_key)

    messages = [
        {"role": "user", "content": task},
    ]

    print(f"\n[agent] model={model} max_turns={max_turns}")
    print("[agent] starting task...\n")
    print("=" * 70)

    turn = 0
    while turn < max_turns:
        turn += 1
        print(f"\n--- turn {turn} ---")

        response = client.messages.create(
            model=model,
            max_tokens=4096,
            system=SYSTEM_PROMPT,
            tools=[BASH_TOOL],
            messages=messages,
        )

        # Collect text and tool uses from this response
        assistant_content = response.content
        messages.append({"role": "assistant", "content": assistant_content})

        tool_uses = []
        for block in assistant_content:
            if block.type == "text":
                print(block.text)
            elif block.type == "tool_use":
                tool_uses.append(block)

        if response.stop_reason == "end_turn" and not tool_uses:
            print("\n[agent] finished (end_turn, no pending tools)")
            break

        if not tool_uses:
            print(f"\n[agent] stop_reason={response.stop_reason}, no tool calls — done")
            break

        # Execute all tool calls and collect results
        tool_results = []
        for tu in tool_uses:
            cmd = tu.input.get("command", "")
            print(f"\n$ {cmd}")
            output = run_bash(cmd, slate_dir)
            print(output)
            tool_results.append({
                "type": "tool_result",
                "tool_use_id": tu.id,
                "content": output,
            })

        messages.append({"role": "user", "content": tool_results})

    else:
        print(f"\n[agent] reached max_turns={max_turns}")

    print("\n" + "=" * 70)
    return messages


# ---------------------------------------------------------------------------
# Feedback extraction
# ---------------------------------------------------------------------------

def extract_feedback(slate_dir: str) -> str:
    env = os.environ.copy()
    env["PATH"] = str(SLATE_BIN.parent) + ":" + env.get("PATH", "")

    result = subprocess.run(
        [str(SLATE_BIN), "--slate-dir", slate_dir, "read", "/mem/feedback.md"],
        capture_output=True,
        text=True,
        env=env,
    )
    if result.returncode == 0 and result.stdout.strip():
        return result.stdout.strip()

    # Fallback: check output dir
    result2 = subprocess.run(
        [str(SLATE_BIN), "--slate-dir", slate_dir, "ls", "/mem"],
        capture_output=True,
        text=True,
        env=env,
    )
    return f"(feedback.md not found)\n\nFiles in /mem:\n{result2.stdout}"


# ---------------------------------------------------------------------------
# Main
# ---------------------------------------------------------------------------

def main():
    parser = argparse.ArgumentParser(description="Slate agent integration test")
    parser.add_argument("--task", default=DEFAULT_TASK, help="Task to give the agent")
    parser.add_argument("--model", default="claude-sonnet-4-6", help="Claude model ID")
    parser.add_argument("--max-turns", type=int, default=30, help="Max agent turns")
    parser.add_argument(
        "--keep-data",
        action="store_true",
        help="Keep the temporary slate data dir after the run",
    )
    args = parser.parse_args()

    # Build slate if needed
    if not SLATE_BIN.exists():
        build_slate()
    else:
        print(f"[build] using existing binary at {SLATE_BIN}")

    # Temp slate data dir so we don't pollute ~/.slate
    slate_dir = tempfile.mkdtemp(prefix="slate-agent-test-")
    print(f"[data] slate dir: {slate_dir}")

    daemon_proc = None
    try:
        daemon_proc = start_daemon(slate_dir)
        wait_for_api()

        messages = run_agent(args.task, slate_dir, args.model, args.max_turns)

        print("\n\n=== AGENT FEEDBACK ===\n")
        feedback = extract_feedback(slate_dir)
        print(feedback)

        # Save full transcript
        transcript_path = Path(slate_dir) / "transcript.json"
        with open(transcript_path, "w") as f:
            # Serialize content blocks to dicts for JSON
            serializable = []
            for m in messages:
                c = m["content"]
                if isinstance(c, list):
                    serializable.append({
                        "role": m["role"],
                        "content": [
                            b.model_dump() if hasattr(b, "model_dump") else b
                            for b in c
                        ],
                    })
                else:
                    serializable.append(m)
            json.dump(serializable, f, indent=2)
        print(f"\n[transcript] saved to {transcript_path}")

        if args.keep_data:
            print(f"[data] keeping slate dir: {slate_dir}")
        else:
            import shutil
            shutil.rmtree(slate_dir, ignore_errors=True)
            print(f"[data] cleaned up {slate_dir}")

    except KeyboardInterrupt:
        print("\n[interrupted]")
    finally:
        if daemon_proc:
            stop_daemon(daemon_proc)


if __name__ == "__main__":
    main()
