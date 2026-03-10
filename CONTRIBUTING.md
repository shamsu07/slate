# Contributing

## Development Setup

- Install Go 1.25+.
- Ensure a working C toolchain is available because `github.com/mattn/go-sqlite3` requires CGO.
- Build with `make build`.

## Quality Gates

Before opening a pull request, run:

```bash
make build
make test
make lint
```

If you change daemon, API, mount, or persistence behavior, also do a local smoke test:

```bash
./bin/slate daemon
./bin/slate status --json
./bin/slate doctor
```

## Code Style

- Use `gofmt`.
- Keep package names short and lowercase.
- Prefer extending an existing layer over adding a parallel abstraction.
- Preserve the core product rule: files are for context, actions are for execution.
- Add regression tests next to the touched package.

## Pull Requests

Each PR should include:

- A short description of the user-visible behavior change.
- Verification steps you ran.
- CLI or API examples when the external contract changes.
- Notes about migrations, compatibility, or rollout concerns when relevant.

## Security-Sensitive Changes

Be explicit about changes to:

- action execution policy
- HTTP or mount authentication
- persistence and schema behavior
- API error contracts
- daemon binding, transport behavior, or request validation

See `SECURITY.md` for reporting guidance.
