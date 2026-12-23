# Codex Batch 6 evidence

Verification target: `497374b10e3d62a00375880966ace6a6d651df39`.

This directory contains evidence produced in the isolated `codex/batch-06`
worktree. The primary `integration/p1` worktree and Claude's active worktree
were not modified.

Current evidence:

- `unit-regression.txt`: `go test -count=1 ./...`, exit 0.
- `scenario-a.json`: prior disposable P2 Scenario A metrics, seed 20261230.

The attempted fresh classification run was interrupted before writing a metrics
file because Docker Desktop's engine became unavailable. No result from that
attempt is claimed.
