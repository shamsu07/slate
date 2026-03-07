# Slate — Quick Reference

Slate is a local context runtime for coding agents.
It gives agents a stable filesystem for storing context, notes, and plans.

## Start the daemon

```
./slate daemon
```

It prints a readiness line when ready:
```
READY url=http://127.0.0.1:36587 ...
```

## Basic usage (CLI)

```
./slate ls /mem
./slate write /mem/notes.md "hello"
./slate read /mem/notes.md
./slate rm /mem/notes.md
./slate history /mem/notes.md
./slate status --json
./slate doctor
```

## Basic usage (HTTP API)

All endpoints are at `http://localhost:36587/_api/v1/`

```
curl http://localhost:36587/_api/v1/health
curl http://localhost:36587/_api/v1/ls/mem
curl http://localhost:36587/_api/v1/files/mem/notes.md
curl -X PUT http://localhost:36587/_api/v1/files/mem/notes.md -d "content"
```

That's all you need to get started.
