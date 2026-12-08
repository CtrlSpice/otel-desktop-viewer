# Security policy

Thank you for helping keep OTel Desktop Viewer and its users safe. We appreciate
the time and care it takes to report security issues responsibly.

## Supported versions

Security fixes apply to the latest release of OTel Desktop Viewer. Check
[GitHub Releases](https://github.com/CtrlSpice/otel-desktop-viewer/releases/latest)
for the current version.

## Reporting a vulnerability

Please use GitHub private vulnerability reporting under the repository's
[Security tab](https://github.com/CtrlSpice/otel-desktop-viewer/security) instead
of opening a public issue. Sharing details privately gives us time to investigate
and prepare a fix before details become public.

To help us reproduce and fix the issue, please include:

- Steps to reproduce it, plus a small sample if helpful.
- The version you used (run `otel-desktop-viewer --version`, or share the commit
  SHA if you built from source).
- What happened and what you expected instead.

## Scope

OTel Desktop Viewer is a local developer tool meant for `localhost`, not an
internet-facing service. Running without login on `localhost` is intentional.

We welcome reports around:

- Untrusted file imports.
- SQL handling.
- Desktop app boundaries.
- Unintended network exposure.

## Response expectations

OTel Desktop Viewer is a community-maintained open-source project, and reports are
handled on a best-effort schedule. Thank you for your patience. We will
coordinate with you before any public disclosure.
