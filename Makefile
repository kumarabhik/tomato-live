# Developer targets. Integration tests need real PostgreSQL and Redis; `make up`
# starts them from deploy/compose.yaml (ports bound to 127.0.0.1).
COMPOSE      := docker compose -f deploy/compose.yaml --env-file deploy/.env
PG_PORT      ?= 55432
REDIS_PORT   ?= 56379
TEST_DATABASE_URL ?= postgres://tomato:$(shell grep -E '^POSTGRES_PASSWORD=' deploy/.env 2>/dev/null | cut -d= -f2-)@127.0.0.1:$(PG_PORT)/postgres?sslmode=disable
TEST_REDIS_URL    ?= redis://127.0.0.1:$(REDIS_PORT)/1
export TEST_DATABASE_URL TEST_REDIS_URL

.PHONY: build test integration race concurrency lint fmt-check vet image up deps down migrate smoke invariants web-test web-e2e

build:
	CGO_ENABLED=0 go build -trimpath -o bin/tomato ./cmd/tomato

test:
	go test ./...

# Real-dependency suite (build tag `integration`); fails, never skips, when
# TEST_DATABASE_URL / TEST_REDIS_URL are missing.
integration:
	go test -tags integration -count=1 ./...

race:
	go test -race -tags integration -count=1 ./...

# Race suites repeated with the race detector (barrier-synchronized).
concurrency:
	go test -race -tags integration -count=5 -run 'TestConcurrent|TestDeterministic|TestRefund|TestOrdersCompete|TestReservationLockWait|TestWorkerCrash|TestCohortIsolation|TestEvalCohortIsolation|TestRotateHydrate|TestOfferExpiryRedispatches|TestAcceptVersusExpiry|TestAcceptAcquiringLocks|TestCancelVersus|TestPickupVersusRevoke|TestPickupKeepsCapacity|TestWake|TestReconnect|TestReconciler|TestRedisFlushAndRecovery|TestSessionSequenceState|TestColdHydrateUnderLock|TestOutboxRelay|TestOutboxConcurrentRelays|TestTrack|TestSweeperCounts' ./tests/integration/

# End-to-end smoke against the local compose stack (needs EVAL_MODE=true).
smoke:
	bash scripts/smoke_local.sh

# Independent invariant SQL against the local compose database.
invariants:
	$(COMPOSE) exec -T postgres psql -U tomato -d tomato -v ON_ERROR_STOP=1 < tests/sql/p0_invariants.sql
	$(COMPOSE) exec -T postgres psql -U tomato -d tomato -v ON_ERROR_STOP=1 < tests/sql/p1_invariants.sql

fmt-check:
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

vet:
	go vet ./...
	go vet -tags integration ./...

lint: fmt-check vet

image:
	docker build -t tomato:local .

# Start only PostgreSQL and Redis (for integration tests).
deps:
	$(COMPOSE) up -d --wait postgres redis

# Full local stack: postgres, redis, migrate, api, worker.
up:
	$(COMPOSE) up -d --build --wait

migrate:
	$(COMPOSE) run --rm migrate

down:
	$(COMPOSE) down

# Tracker page (internal/transport/http/web): JS unit tests (Node >= 20).
web-test:
	node --test tests/web/tracker.test.mjs

# Tracker client against the running local stack (real order lifecycle).
web-e2e:
	WEBHOOK_SECRET="$$(grep '^PAYMENT_WEBHOOK_SECRET=' deploy/.env | cut -d= -f2- | tr -d '\r')" node tests/web/e2e_tracker.mjs http://127.0.0.1:8080
