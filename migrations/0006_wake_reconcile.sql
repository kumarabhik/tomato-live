-- 0006 capacity wake consumer and reconciliation (ROADMAP P1-16..P1-18,
-- P1-03 reconciler; design §8.1, §7.2, §13). Additive only.

-- Why a wake event ended, which job it scheduled, and its last error. Rows
-- finalised before this migration keep NULLs (no wake consumer existed, so
-- every pre-0006 row is still QUEUED).
ALTER TABLE wake_events
    ADD COLUMN outcome_reason text NULL CHECK (outcome_reason IS NULL OR length(outcome_reason) BETWEEN 1 AND 200),
    ADD COLUMN scheduled_job_id uuid NULL REFERENCES dispatch_jobs(id),
    ADD COLUMN last_error text NULL CHECK (last_error IS NULL OR length(last_error) <= 1000);
ALTER TABLE wake_events
    ADD CONSTRAINT wake_consumed_has_job CHECK (state <> 'CONSUMED' OR scheduled_job_id IS NOT NULL);

-- Coalescing of reconnect hints: at most one unfinished RECONNECT wake per rider.
CREATE UNIQUE INDEX uq_wake_reconnect_unfinished ON wake_events(rider_id)
    WHERE release_reason = 'RECONNECT' AND state IN ('QUEUED','RUNNING');

-- Reconciler lookups: unfinished work per order/type, recent releases.
CREATE INDEX ix_jobs_order_type_unfinished ON dispatch_jobs(order_id, type, expected_generation)
    WHERE state IN ('QUEUED','RUNNING');
CREATE INDEX ix_claims_released_at ON slot_claims(released_at) WHERE state = 'RELEASED';
