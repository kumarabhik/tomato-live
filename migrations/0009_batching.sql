-- 0009: optional route-aware batching (P5-02, ADR D38). Additive only.
-- A proposal is the planner's stop sequence for one offer, computed outside
-- any transaction on the rider's plan at base_route_version. It is written in
-- the reservation transaction (only if the rider's route_version still equals
-- base_route_version) and decided once in the accept transaction: APPLIED when
-- the version still matches, otherwise the baseline FIFO plan is used
-- (STALE_FIFO / INVALID_FIFO). The baseline path (FEATURE_BATCHING=false)
-- never writes here.
CREATE TABLE IF NOT EXISTS route_proposals (
    offer_id           uuid PRIMARY KEY REFERENCES offers(id),
    order_id           uuid NOT NULL REFERENCES orders(id),
    rider_id           uuid NOT NULL REFERENCES riders(actor_id),
    base_route_version bigint NOT NULL CHECK (base_route_version >= 0),
    sequence           jsonb NOT NULL CHECK (jsonb_typeof(sequence) = 'array'),
    engine             text NOT NULL CHECK (engine IN ('exact', 'vroom')),
    metrics            jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at         timestamptz NOT NULL DEFAULT clock_timestamp(),
    outcome            text NULL CHECK (outcome IN ('APPLIED', 'STALE_FIFO', 'INVALID_FIFO')),
    decided_at         timestamptz NULL,
    CONSTRAINT proposals_decided_iff_outcome CHECK ((outcome IS NULL) = (decided_at IS NULL))
);
CREATE INDEX IF NOT EXISTS ix_route_proposals_order ON route_proposals(order_id);
