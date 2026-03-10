# Security Policy

## Supported Versions

Security fixes are applied on the default branch.

## Reporting a Vulnerability

Do not open a public GitHub issue for unpatched vulnerabilities.

Report security issues privately to the maintainers with:

- a clear description of the issue
- impact and affected surfaces
- reproduction steps or a proof of concept
- any suggested remediation

The project aims to acknowledge reports promptly and coordinate a fix before public disclosure.

## Security Posture

Slate is a local runtime intended to bind to loopback. Production use should keep that boundary intact.

Sensitive features are opt-in:

- outbound HTTP actions require `allow_http_actions: true`
- local command execution requires `allow_exec_actions: true`

Mounted API credentials should be referenced indirectly through environment-backed auth profiles rather than written into manifests.
