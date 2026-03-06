# Repository Guidelines

## Project Structure & Module Organization
`cmd/slate` contains the CLI entrypoint. Most code lives under `internal/`: `cli` defines commands, `daemon` manages startup and lifecycle, `transport/{api,webdav}` exposes the local runtime, `vfs` is the file abstraction layer, `action` implements the native action surface, `state` owns SQLite persistence and history, and `provider/memory` is the built-in context provider. Shared public config types live in `pkg/config`. Template and mandate assets live in `internal/assets` and `templates`. Local agent-only planning docs live under `docs/dev/`.

## Build, Test, and Development Commands
- `make build`: build `bin/slate` with version metadata.
- `make test`: run the full test suite with race detection.
- `make test-integration`: run integration-tagged tests.
- `make lint`: run `golangci-lint`.
- `./bin/slate daemon`: start the local runtime.
- `./bin/slate status --json`: inspect daemon readiness and mount state.
- `./bin/slate ls /mem` and `./bin/slate read /mem/CLAUDE.md`: use the workspace without requiring a WebDAV mount.

## Coding Style & Naming Conventions
Use standard Go formatting (`gofmt`) and keep package names short and lowercase. Exported names use `CamelCase`; internal helpers use `camelCase`. Keep functions focused and prefer extending an existing layer over adding a parallel abstraction. Preserve the product rule: files are for context, actions are for execution. Do not reintroduce removed surfaces such as FUSE, public sessions, or transport-specific feature branches.

## Testing Guidelines
Add `_test.go` coverage next to the touched package. Prefer regression tests over happy-path-only tests, especially in `internal/state`, `internal/transport/api`, `internal/transport/webdav`, and `internal/cli`. If you change persistence behavior, test both fresh database creation and schema upgrade paths. Validate agent-facing output contracts such as API error codes, health metadata, and CLI readiness behavior.

## Commit & Pull Request Guidelines
Use short imperative commit subjects, optionally scoped, for example `transport/api: add structured error codes`. Pull requests should explain the user-visible behavior change, list verification steps (`make test`, `make lint`, manual daemon smoke test when relevant), and include concrete CLI/API examples when the contract changes.
