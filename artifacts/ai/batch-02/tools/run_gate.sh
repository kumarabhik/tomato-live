#!/usr/bin/env bash
# AI batch 2 local gate (Go part): export the committed tree and run static,
# unit, targeted, repeat, race (container), negative-control and real
# PostgreSQL/Redis integration checks. Usage (from the worktree root):
#   TEST_DATABASE_URL=... TEST_REDIS_URL=... bash artifacts/ai/batch-02/tools/run_gate.sh
set -u
W=$(pwd); G=$W/artifacts/ai/batch-02/gate; SHA=$(git rev-parse --short HEAD)
SRC=${GATE_SRC:-${TMPDIR:-/tmp}/ai-b2-src}
SRCW=$(cygpath -w "$SRC")
rm -rf "$SRC"; mkdir -p "$SRC" "$G"; git archive "$SHA" | tar -x -C "$SRC"
PKGS="./internal/infrastructure/groq/ ./internal/config/ ./internal/application/support/ ./internal/infrastructure/anthropic/ ./internal/transport/..."
cd "$SRC"
{ echo "# Static checks on a git-archive export of $SHA (committed tree only). Claude-executed. $(date -Iseconds)"
  echo '$ gofmt -l .'; gofmt -l .; echo "exit=$?"
  echo '$ go vet ./...'; go vet ./...; echo "exit=$?"
  echo '$ go vet -tags integration ./tests/integration/'; go vet -tags integration ./tests/integration/; echo "exit=$?"
  echo '$ go build ./...'; go build ./...; echo "exit=$?"
  echo '$ go mod verify'; go mod verify; echo "exit=$?"
  echo "\$ git diff --stat f31a2e6 $SHA -- go.mod go.sum   (empty = no dependency change since the plan base)"; git -C "$W" diff --stat f31a2e6 "$SHA" -- go.mod go.sum; echo "exit=$?"
} > "$G/01-static.txt" 2>&1
{ echo "# Full unit suite (go test -count=1 ./...) on export of $SHA. tests/integration (build tag integration) is not compiled here; see 07. Claude-executed. $(date -Iseconds)"
  go test -count=1 ./... 2>&1; echo "exit=$?"; } > "$G/02-unit-all.txt"
{ echo "# Targeted verbose: support (incl. AI-05..09 tests), groq adapter + I14 behavioural tests, config, anthropic, transport. Export of $SHA. Claude-executed. $(date -Iseconds)"
  go test -count=1 -v $PKGS 2>&1 | grep -E '^(=== RUN|\s*--- |ok|FAIL|PASS)'; echo "exit=${PIPESTATUS[0]}"; } > "$G/03-targeted-verbose.txt"
{ echo "# Repeat x5 (timing-sensitive deadline/cancellation/revalidation tests) on export of $SHA. Claude-executed. $(date -Iseconds)"
  go test -count=5 ./internal/infrastructure/groq/ ./internal/application/support/ 2>&1; echo "exit=$?"; } > "$G/04-repeat-x5.txt"
{ echo "# Race detector (golang:1.26.3-bookworm, --cpus 2, read-only export of $SHA, module cache volume tomato-gomod), -count=3. Claude-executed. $(date -Iseconds)"
  MSYS_NO_PATHCONV=1 docker run --rm --cpus 2 -v "$SRCW":/src:ro -v tomato-gomod:/go/pkg/mod -w /src -e GOFLAGS=-buildvcs=false -e GOCACHE=/tmp/gocache \
    golang:1.26.3-bookworm go test -race -count=3 $PKGS ./cmd/tomato/ 2>&1; echo "exit=$?"; } > "$G/05-race.txt"
{ echo "# Negative control (mutation) on export of $SHA: python -I artifacts/ai/batch-02/tools/negative_control.py <export>. Claude-executed. $(date -Iseconds)"
  python -I "$W/artifacts/ai/batch-02/tools/negative_control.py" "$(cygpath -m "$SRC")" 2>&1 | tr -d '\r'; } > "$G/06-negative-control.txt"
{ echo "# Real PostgreSQL/Redis integration (tag integration), export of $SHA: Groq HTTP-level tests (local fake GroqCloud) + existing support tests. Fresh database per test; Redis db 1. Claude-executed. $(date -Iseconds)"
  go test -tags integration -count=1 -v -timeout 900s -run 'TestGroq|TestSupport' ./tests/integration/ 2>&1 | grep -E '^(=== RUN|\s*--- |ok|FAIL|PASS|\s+support_groq_test.go:[0-9]+:)'; echo "exit=${PIPESTATUS[0]}"; } > "$G/07-integration-support.txt"
cd "$W"
for f in 01-static 02-unit-all 03-targeted-verbose 04-repeat-x5 05-race 07-integration-support; do printf '%-26s %s\n' "$f" "$(grep -E '^exit=' "$G/$f.txt" | tr '\n' ' ')"; done
tail -1 "$G/06-negative-control.txt"
