#!/usr/bin/env bash
# AI batch 1 local gate: export the committed tree and run static, unit,
# targeted, repeat, race (container) and negative-control checks.
# Usage: bash artifacts/ai/batch-01/tools/run_gate.sh   (from the worktree root)
set -u
W=$(pwd); G=$W/artifacts/ai/batch-01/gate; SHA=$(git rev-parse --short HEAD)
SRC=${GATE_SRC:-${TMPDIR:-/tmp}/ai-b1-src}
SRCW=$(cygpath -w "$SRC")
rm -rf "$SRC"; mkdir -p "$SRC" "$G"; git archive "$SHA" | tar -x -C "$SRC"
PKGS="./internal/infrastructure/groq/ ./internal/config/ ./internal/application/support/ ./internal/infrastructure/anthropic/"
cd "$SRC"
{ echo "# Static checks on a git-archive export of $SHA (committed tree only). Claude-executed. $(date -Iseconds)"
  echo '$ gofmt -l .'; gofmt -l .; echo "exit=$?"
  echo '$ go vet ./...'; go vet ./...; echo "exit=$?"
  echo '$ go build ./...'; go build ./...; echo "exit=$?"
  echo '$ go mod verify'; go mod verify; echo "exit=$?"
  echo "\$ git diff --stat f31a2e6 $SHA -- go.mod go.sum   (empty = no dependency change)"; git -C "$W" diff --stat f31a2e6 "$SHA" -- go.mod go.sum; echo "exit=$?"
} > "$G/01-static.txt" 2>&1
{ echo "# Full unit suite (go test -count=1 ./...) on export of $SHA. Host integration tests (tests/integration, build tag integration) are not compiled in this unit run. Claude-executed. $(date -Iseconds)"
  go test -count=1 ./... 2>&1; echo "exit=$?"; } > "$G/02-unit-all.txt"
{ echo "# Targeted verbose: groq adapter + service-level, config, existing support (authorization/grounding/fallback) and existing Anthropic adapter tests. Export of $SHA. Claude-executed. $(date -Iseconds)"
  go test -count=1 -v $PKGS 2>&1 | grep -E '^(=== RUN|\s*--- |ok|FAIL|PASS)'; echo "exit=${PIPESTATUS[0]}"; } > "$G/03-targeted-verbose.txt"
{ echo "# Repeat x5 (timing-sensitive deadline/cancellation tests) on export of $SHA. Claude-executed. $(date -Iseconds)"
  go test -count=5 $PKGS 2>&1; echo "exit=$?"; } > "$G/04-repeat-x5.txt"
{ echo "# Race detector (golang:1.26.3-bookworm, --cpus 2, read-only export of $SHA, module cache volume tomato-gomod), -count=3. Claude-executed. $(date -Iseconds)"
  MSYS_NO_PATHCONV=1 docker run --rm --cpus 2 -v "$SRCW":/src:ro -v tomato-gomod:/go/pkg/mod -w /src -e GOFLAGS=-buildvcs=false -e GOCACHE=/tmp/gocache \
    golang:1.26.3-bookworm go test -race -count=3 $PKGS ./cmd/tomato/ 2>&1; echo "exit=$?"; } > "$G/05-race.txt"
{ echo "# Negative control (mutation) on export of $SHA: python -I artifacts/ai/batch-01/tools/negative_control.py <export>. Claude-executed. $(date -Iseconds)"
  python -I "$W/artifacts/ai/batch-01/tools/negative_control.py" "$(cygpath -m "$SRC")" 2>&1 | tr -d '\r'; } > "$G/06-negative-control.txt"
cd "$W"
for f in 01-static 02-unit-all 03-targeted-verbose 04-repeat-x5 05-race; do printf '%-22s %s\n' "$f" "$(grep -E '^exit=' "$G/$f.txt" | tr '\n' ' ')"; done
tail -2 "$G/06-negative-control.txt"
