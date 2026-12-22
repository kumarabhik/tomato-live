-- 0007 live tracking support (ROADMAP P2-02, P2-03; design §10.1, §14).
-- Additive only.

-- ETA prediction snapshots, kept apart from actual outcomes
-- (orders.delivered_at). Written best-effort outside business transactions,
-- at most one per order per method per minute; never read by dispatch.
CREATE TABLE eta_predictions (
    id                   uuid PRIMARY KEY,
    order_id             uuid NOT NULL REFERENCES orders(id),
    order_status         text NOT NULL CHECK (order_status IN ('PLACED','ACCEPTED','READY','PICKED_UP')),
    method               text NOT NULL CHECK (length(method) BETWEEN 1 AND 32),
    eta_seconds          integer NOT NULL CHECK (eta_seconds >= 0),
    predicted_arrival_at timestamptz NOT NULL,
    promised_at          timestamptz NOT NULL,
    location_observed_at timestamptz NULL,
    stops_before         integer NOT NULL DEFAULT 0 CHECK (stops_before >= 0),
    created_at           timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX ix_eta_predictions_order ON eta_predictions(order_id, created_at DESC);

-- Outbox relay (P2-03): expired relay leases are re-leased; a published row
-- never holds a lease.
CREATE INDEX ix_outbox_lease_expired ON outbox_events(lease_until) WHERE published_at IS NULL AND lease_until IS NOT NULL;
-- No release before 0007 leased outbox rows; clear any stray lease on an
-- already-published row so the constraint holds for every existing database.
UPDATE outbox_events SET lease_token = NULL, lease_until = NULL
WHERE published_at IS NOT NULL AND (lease_token IS NOT NULL OR lease_until IS NOT NULL);
ALTER TABLE outbox_events
    ADD CONSTRAINT outbox_published_no_lease CHECK (published_at IS NULL OR lease_token IS NULL);
