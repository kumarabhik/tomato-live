-- 0003 durable job queue (design §7.2) and the mock payment provider ledger.
-- dispatch_jobs is THE queue for every async job type, including the P1
-- dispatch/expiry jobs; P0 uses it for REFUND and auto-cancel timers.
-- Invariants I10 (durable work atomic with business mutation), I13 (stale
-- leases cannot duplicate effects: lease_token-conditional ack/retry).

CREATE TABLE dispatch_jobs (
    id                  uuid PRIMARY KEY,
    dedup_key           text NOT NULL UNIQUE CHECK (length(dedup_key) BETWEEN 1 AND 255),
    type                text NOT NULL CHECK (type IN ('DISPATCH_ORDER','EXPIRE_OFFER','REFUND',
                            'AUTO_CANCEL_UNPAID','AUTO_CANCEL_UNACCEPTED','OFFLINE_REVOKE')),
    order_id            uuid NULL REFERENCES orders(id),
    offer_id            uuid NULL,      -- FK to offers is added with the offers table (P1-01)
    receipt_id          uuid NULL REFERENCES payment_receipts(id),
    expected_generation bigint NULL CHECK (expected_generation IS NULL OR expected_generation >= 0),
    run_at              timestamptz NOT NULL DEFAULT clock_timestamp(),
    state               text NOT NULL DEFAULT 'QUEUED' CHECK (state IN ('QUEUED','RUNNING','DONE','DEAD')),
    lease_token         uuid NULL,
    lease_until         timestamptz NULL,
    attempts            integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    max_attempts        integer NOT NULL DEFAULT 25 CHECK (max_attempts >= 1),
    last_error          text NULL CHECK (last_error IS NULL OR length(last_error) <= 1000),
    created_at          timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at          timestamptz NOT NULL DEFAULT clock_timestamp(),
    completed_at        timestamptz NULL,
    CONSTRAINT jobs_lease_iff_running CHECK ((state = 'RUNNING') = (lease_token IS NOT NULL AND lease_until IS NOT NULL)),
    CONSTRAINT jobs_completed_iff_done CHECK ((state = 'DONE') = (completed_at IS NOT NULL)),
    CONSTRAINT jobs_refund_has_receipt CHECK (type <> 'REFUND' OR receipt_id IS NOT NULL),
    CONSTRAINT jobs_order_scoped CHECK (type = 'REFUND' OR order_id IS NOT NULL)
);
CREATE INDEX ix_jobs_due ON dispatch_jobs(run_at) WHERE state = 'QUEUED';
CREATE INDEX ix_jobs_lease_expired ON dispatch_jobs(lease_until) WHERE state = 'RUNNING';
CREATE INDEX ix_jobs_order ON dispatch_jobs(order_id) WHERE order_id IS NOT NULL;
CREATE INDEX ix_jobs_receipt ON dispatch_jobs(receipt_id) WHERE receipt_id IS NOT NULL;

-- Stand-in for an external payment provider's idempotent refund ledger. No
-- real money moves. The provider is called outside business locks and dedups
-- by idempotency key, exactly as a real provider would; one row = one mock
-- money movement.
CREATE TABLE mock_payment_provider_refunds (
    idempotency_key text PRIMARY KEY CHECK (length(idempotency_key) BETWEEN 1 AND 255),
    amount          numeric(18,2) NOT NULL CHECK (amount > 0),
    created_at      timestamptz NOT NULL DEFAULT clock_timestamp()
);
