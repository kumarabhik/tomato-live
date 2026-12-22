-- 0004 dispatch schema (design §5, §5.1, §7, §8; ROADMAP P1-01).
-- Offers, physical-slot claims, durable wake events and the rider-owned stop
-- plan. Capacity is enforced by one live claim per physical rider slot
-- (rider_slots from 0001, exactly 1..capacity per rider); there is no
-- assigned_count anywhere. Invariants: I03 (one live claim and one pending
-- offer per order), I04 (one live claim per slot), I05/I06 (offer <-> claim
-- identity, by composite FK), I08 (released claims carry a reason), I10 (wake
-- work per release), I17 (active stops unique per order and type).

-- Offers: one row per reservation attempt. Historical rows are immutable once
-- they leave PENDING (enforced in code paths and checked by tests/sql).
CREATE TABLE offers (
    id          uuid PRIMARY KEY,
    order_id    uuid NOT NULL REFERENCES orders(id),
    rider_id    uuid NOT NULL,
    slot_no     integer NOT NULL,
    generation  bigint NOT NULL CHECK (generation >= 1),
    attempt_no  integer NOT NULL CHECK (attempt_no >= 1),
    state       text NOT NULL CHECK (state IN ('PENDING','ACCEPTED','EXPIRED','DECLINED','CANCELLED')),
    created_at  timestamptz NOT NULL,
    expires_at  timestamptz NOT NULL,
    accepted_at timestamptz NULL,
    ended_at    timestamptz NULL,
    FOREIGN KEY (rider_id, slot_no) REFERENCES rider_slots(rider_id, slot_no),
    UNIQUE (order_id, attempt_no),
    -- Composite identity referenced by slot_claims so a claim can only point
    -- at an offer for the same order, rider and physical slot.
    UNIQUE (id, order_id, rider_id, slot_no),
    CONSTRAINT offers_deadline_after_create CHECK (expires_at > created_at),
    CONSTRAINT offers_accepted_iff_state CHECK ((state = 'ACCEPTED') = (accepted_at IS NOT NULL)),
    CONSTRAINT offers_ended_iff_state CHECK ((state IN ('EXPIRED','DECLINED','CANCELLED')) = (ended_at IS NOT NULL)),
    CONSTRAINT offers_accept_before_deadline CHECK (accepted_at IS NULL OR accepted_at < expires_at)
);
CREATE UNIQUE INDEX uq_pending_order_offer ON offers(order_id) WHERE state = 'PENDING';
-- Rider offer polling: indexed pending rows only (design §5 "avoid
-- high-cardinality joins for offer polling").
CREATE INDEX ix_offers_rider_pending ON offers(rider_id, expires_at) WHERE state = 'PENDING';
CREATE INDEX ix_offers_order ON offers(order_id, attempt_no);

CREATE TABLE slot_claims (
    id             uuid PRIMARY KEY,
    order_id       uuid NOT NULL REFERENCES orders(id),
    rider_id       uuid NOT NULL,
    slot_no        integer NOT NULL,
    offer_id       uuid NOT NULL,
    state          text NOT NULL CHECK (state IN ('RESERVED','ASSIGNED','RELEASED')),
    reserved_at    timestamptz NOT NULL,
    assigned_at    timestamptz NULL,
    released_at    timestamptz NULL,
    release_reason text NULL CHECK (release_reason IN ('DELIVERED','CANCELLED','EXPIRED','DECLINED','OFFLINE_REVOKED')),
    FOREIGN KEY (rider_id, slot_no) REFERENCES rider_slots(rider_id, slot_no),
    FOREIGN KEY (offer_id, order_id, rider_id, slot_no) REFERENCES offers(id, order_id, rider_id, slot_no),
    CONSTRAINT claims_released_iff_reason CHECK ((state = 'RELEASED') = (released_at IS NOT NULL AND release_reason IS NOT NULL)),
    CONSTRAINT claims_reason_only_released CHECK (state = 'RELEASED' OR release_reason IS NULL),
    CONSTRAINT claims_reserved_not_assigned CHECK (state <> 'RESERVED' OR assigned_at IS NULL),
    CONSTRAINT claims_assigned_has_time CHECK (state <> 'ASSIGNED' OR assigned_at IS NOT NULL)
);
CREATE UNIQUE INDEX uq_live_order_claim ON slot_claims(order_id) WHERE state IN ('RESERVED','ASSIGNED');
CREATE UNIQUE INDEX uq_live_slot_claim ON slot_claims(rider_id, slot_no) WHERE state IN ('RESERVED','ASSIGNED');
CREATE UNIQUE INDEX uq_claim_offer ON slot_claims(offer_id);
CREATE INDEX ix_claims_rider_live ON slot_claims(rider_id) WHERE state IN ('RESERVED','ASSIGNED');
CREATE INDEX ix_claims_revoked ON slot_claims(order_id, rider_id) WHERE release_reason = 'OFFLINE_REVOKED';

-- The 0003 queue gains its offer reference and per-type shape checks.
ALTER TABLE dispatch_jobs
    ADD CONSTRAINT jobs_offer_fk FOREIGN KEY (offer_id) REFERENCES offers(id),
    ADD CONSTRAINT jobs_expire_has_offer CHECK (type <> 'EXPIRE_OFFER' OR offer_id IS NOT NULL),
    ADD CONSTRAINT jobs_dispatch_has_generation CHECK (type <> 'DISPATCH_ORDER' OR expected_generation IS NOT NULL);
CREATE INDEX ix_jobs_offer ON dispatch_jobs(offer_id) WHERE offer_id IS NOT NULL;

-- Durable targeted wake work: one row per freed slot (design §8.1, D09). The
-- consumer is P1-16; rows are written atomically with every release from
-- P1-10 onward so no release is ever lost. No shared counter row.
CREATE TABLE wake_events (
    id             uuid PRIMARY KEY,
    source_key     text NOT NULL UNIQUE CHECK (length(source_key) BETWEEN 1 AND 255),
    rider_id       uuid NOT NULL REFERENCES riders(actor_id),
    scope          text NOT NULL CHECK (length(scope) BETWEEN 1 AND 100),
    claim_id       uuid NULL REFERENCES slot_claims(id),
    release_reason text NOT NULL CHECK (release_reason IN ('DELIVERED','CANCELLED','EXPIRED','DECLINED','OFFLINE_REVOKED','RECONNECT')),
    state          text NOT NULL DEFAULT 'QUEUED'
                   CHECK (state IN ('QUEUED','RUNNING','CONSUMED','NO_ELIGIBLE_WORK','OBSOLETE','DEAD')),
    run_at         timestamptz NOT NULL DEFAULT clock_timestamp(),
    attempts       integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    lease_token    uuid NULL,
    lease_until    timestamptz NULL,
    outcome_at     timestamptz NULL,
    created_at     timestamptz NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT wake_lease_iff_running CHECK ((state = 'RUNNING') = (lease_token IS NOT NULL AND lease_until IS NOT NULL)),
    CONSTRAINT wake_outcome_iff_final CHECK ((state IN ('CONSUMED','NO_ELIGIBLE_WORK','OBSOLETE','DEAD')) = (outcome_at IS NOT NULL))
);
CREATE INDEX ix_wake_due ON wake_events(run_at) WHERE state = 'QUEUED';
CREATE INDEX ix_wake_lease_expired ON wake_events(lease_until) WHERE state = 'RUNNING';

-- Rider-owned baseline stop plan (design §10, D19). Written from P1-11
-- (accept); mutations serialize on the rider row and bump riders.route_version.
CREATE TABLE route_stops (
    id           uuid PRIMARY KEY,
    rider_id     uuid NOT NULL REFERENCES riders(actor_id),
    order_id     uuid NOT NULL REFERENCES orders(id),
    claim_id     uuid NOT NULL REFERENCES slot_claims(id),
    type         text NOT NULL CHECK (type IN ('PICKUP','DROPOFF')),
    position     integer NOT NULL CHECK (position >= 0),
    lat          double precision NOT NULL CHECK (lat BETWEEN -85.05112878 AND 85.05112878),
    lng          double precision NOT NULL CHECK (lng BETWEEN -180 AND 180),
    active       boolean NOT NULL DEFAULT true,
    created_at   timestamptz NOT NULL DEFAULT clock_timestamp(),
    completed_at timestamptz NULL,
    CONSTRAINT stops_inactive_has_time CHECK (active OR completed_at IS NOT NULL)
);
CREATE UNIQUE INDEX uq_active_stop_order_type ON route_stops(order_id, type) WHERE active;
CREATE INDEX ix_stops_rider_active ON route_stops(rider_id, position) WHERE active;
