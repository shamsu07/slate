# FB-2026-03-06-001: Exec API Feedback From Claude Code

## Metadata

- Reviewed: 2026-03-06
- Reported area: `POST /_api/v1/actions/exec`
- Source: real agent journal written through Slate at `/mem/feedback/slate-exec-api-feedback.md`
- Reported against: local Slate v1 runtime
- Status: reviewed, triaged, and implemented for v1.1 on the current branch

## Raw Feedback Summary

The agent used the exec action to run `go test ./...` and reported:
- the happy path was simple and predictable
- `exit_code`, `cwd`, and `duration_ms` were useful
- failures would be hard to debug without `stderr`
- long-running commands need better visibility than one blocking HTTP response
- action auditability was not discoverable during use
- `env`, `timeout`, and `stdin` support were expected
- the API surface was not self-documenting

The original journal rated the experience `6.5/10`.

## Validation Against Current Code

### Already Implemented

These parts of the feedback were valid for the observed run, but are not current code gaps anymore:
- exec responses now include `stderr`
- exec requests now support `env`
- exec requests now support `timeout_ms`
- action audit is stored and exposed through `GET /_api/v1/actions/logs` and `GET /_api/v1/audit`

This means the main remaining issue is not raw capability. It is discoverability.

### Remaining Valid

- Exec is still synchronous only. There is no async job model or streaming output path.
- Exec still has no `stdin` field.

### Addressed On The Current Branch

- `GET /_api/v1` now exposes the API surface and points to audit endpoints.
- `GET /_api/v1/actions` now exposes built-in action contracts.
- The public docs now make the richer exec request and response contract easier for agents to discover.

## Product Decision

The important product lesson is:

If an agent cannot discover a capability quickly, that capability is effectively missing.

The correct response is not to broaden the action surface immediately. The correct response is to make the existing surface legible.

## Accepted Follow-Ups

### V1.1

- add an action discovery endpoint that returns built-in actions and their request or response contract
- make audit history discoverable from the API itself, not only from scattered docs
- tighten agent-facing docs for `stderr`, `timeout_ms`, `env`, `timed_out`, `truncated`, and audit endpoints

Current branch status:
- `GET /_api/v1` now exposes the API surface and points to audit endpoints
- `GET /_api/v1/actions` now exposes built-in action contracts
- the public README now documents the discovery path and the richer exec contract

Result:
- this feedback is considered closed for v1.1

### V1.2

- evaluate async exec or job polling only if repeated real usage shows the synchronous model is a practical limit

## Rejected Or Deferred

- Rejected for now: auto-writing exec logs into `/mem/actions/*.json`
  - reason: it pollutes working context and mixes audit storage with agent memory
  - audit should stay in the audit store and audit API unless there is a stronger product reason to mirror it into files
- Deferred: `stdin` support for exec
  - reason: useful, but lower value than discovery, audit visibility, and action policy work

## Roadmap Links

- [ROADMAP.md](/home/shxms/open-source/slate/docs/dev/ROADMAP.md) includes the accepted follow-ups from this record.
