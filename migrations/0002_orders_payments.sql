-- 0002 orders, idempotency, timeline events, outbox and payment ledger.
-- Design §4-§5, §9; ROADMAP P0-09. Invariants I01, I02, I09, I11, I18.

CREATE TABLE orders (
    id                    uuid PRIMARY KEY,
    customer_id           uuid NOT NULL REFERENCES customers(actor_id),
    restaurant_id         uuid NOT NULL REFERENCES restaurants(actor_id),
    status                text NOT NULL DEFAULT 'PLACED'
                          CHECK (status IN ('PLACED','ACCEPTED','READY','PICKED_UP','DELIVERED','CANCELLED')),
    payment_status        text NOT NULL DEFAULT 'PENDING'
                          CHECK (payment_status IN ('PENDING','PAID','REFUND_PENDING','REFUNDED')),
    total                 numeric(18,2) NOT NULL CHECK (total > 0 AND total <= 10000000.00),
    pickup_lat            double precision NOT NULL CHECK (pickup_lat BETWEEN -85.05112878 AND 85.05112878),
    pickup_lng            double precision NOT NULL CHECK (pickup_lng BETWEEN -180 AND 180),
    dropoff_lat           double precision NOT NULL CHECK (dropoff_lat BETWEEN -85.05112878 AND 85.05112878),
    dropoff_lng           double precision NOT NULL CHECK (dropoff_lng BETWEEN -180 AND 180),
    dropoff_source        text NOT NULL CHECK (dropoff_source IN ('request','customer_seed')),
    items                 jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(items) = 'array'),
    version               bigint NOT NULL DEFAULT 1 CHECK (version >= 1),
    event_seq             bigint NOT NULL DEFAULT 0 CHECK (event_seq >= 0),
    dispatch_generation   bigint NOT NULL DEFAULT 0 CHECK (dispatch_generation >= 0),
    prep_estimate_seconds integer NOT NULL CHECK (prep_estimate_seconds > 0),
    promised_at           timestamptz NOT NULL,
    prep_due_at           timestamptz NULL,
    created_at            timestamptz NOT NULL DEFAULT clock_timestamp(),
    paid_at               timestamptz NULL,
    accepted_at           timestamptz NULL,
    ready_at              timestamptz NULL,
    picked_up_at          timestamptz NULL,
    delivered_at          timestamptz NULL,
    cancelled_at          timestamptz NULL,
    cancel_reason         text NULL,
    -- I02 paid gate: no order progresses past PLACED without an applied receipt.
    CONSTRAINT orders_paid_gate CHECK (status IN ('PLACED','CANCELLED') OR payment_status = 'PAID'),
    -- Refund states only exist for cancelled orders.
    CONSTRAINT orders_refund_only_cancelled CHECK (payment_status NOT IN ('REFUND_PENDING','REFUNDED') OR status = 'CANCELLED'),
    CONSTRAINT orders_paid_at CHECK ((payment_status = 'PENDING') = (paid_at IS NULL)),
    CONSTRAINT orders_accepted_at CHECK (status NOT IN ('ACCEPTED','READY','PICKED_UP','DELIVERED') OR (accepted_at IS NOT NULL AND prep_due_at IS NOT NULL)),
    CONSTRAINT orders_ready_at CHECK (status NOT IN ('READY','PICKED_UP','DELIVERED') OR ready_at IS NOT NULL),
    CONSTRAINT orders_picked_up_at CHECK (status NOT IN ('PICKED_UP','DELIVERED') OR picked_up_at IS NOT NULL),
    CONSTRAINT orders_delivered_at CHECK ((status = 'DELIVERED') = (delivered_at IS NOT NULL)),
    CONSTRAINT orders_cancelled_at CHECK ((status = 'CANCELLED') = (cancelled_at IS NOT NULL)),
    -- No cancellation after pickup.
    CONSTRAINT orders_no_cancel_after_pickup CHECK (status <> 'CANCELLED' OR picked_up_at IS NULL),
    CONSTRAINT orders_version_le_seq CHECK (version <= event_seq + 1)
);
CREATE INDEX ix_orders_customer_created ON orders(customer_id, created_at DESC);
CREATE INDEX ix_orders_restaurant_status ON orders(restaurant_id, status);
CREATE INDEX ix_orders_ready ON orders(ready_at) WHERE status = 'READY';

-- I01: one canonical order per (customer, key). The order FK is deferred so
-- the key row can be reserved before the order row inside one transaction.
CREATE TABLE order_idempotency (
    customer_id     uuid NOT NULL REFERENCES customers(actor_id),
    idem_key        text NOT NULL CHECK (length(idem_key) BETWEEN 1 AND 255),
    payload_hash    text NOT NULL CHECK (payload_hash ~ '^[0-9a-f]{64}$'),
    order_id        uuid NOT NULL UNIQUE REFERENCES orders(id) DEFERRABLE INITIALLY DEFERRED,
    response_status integer NOT NULL CHECK (response_status BETWEEN 200 AND 299),
    response_body   bytea NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (customer_id, idem_key)
);

-- Timeline: event_seq for every event (audit), public_version only for
-- customer-visible ones (D06).
CREATE TABLE order_events (
    order_id       uuid NOT NULL REFERENCES orders(id),
    event_seq      bigint NOT NULL CHECK (event_seq >= 1),
    public_version bigint NULL CHECK (public_version >= 1),
    type           text NOT NULL CHECK (length(type) BETWEEN 1 AND 64),
    payload        jsonb NOT NULL DEFAULT '{}'::jsonb,
    occurred_at    timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (order_id, event_seq)
);
CREATE UNIQUE INDEX uq_public_order_event ON order_events(order_id, public_version)
    WHERE public_version IS NOT NULL;

CREATE TABLE outbox_events (
    event_id       uuid PRIMARY KEY,
    aggregate_type text NOT NULL CHECK (aggregate_type IN ('order','rider','payment')),
    aggregate_id   uuid NOT NULL,
    order_id       uuid NULL,
    event_seq      bigint NULL,
    public_version bigint NULL,
    type           text NOT NULL,
    payload        jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at     timestamptz NOT NULL DEFAULT clock_timestamp(),
    lease_until    timestamptz NULL,
    lease_token    uuid NULL,
    attempts       integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    published_at   timestamptz NULL,
    CHECK ((order_id IS NULL) = (event_seq IS NULL)),
    FOREIGN KEY (order_id, event_seq) REFERENCES order_events(order_id, event_seq)
);
CREATE INDEX ix_outbox_pending ON outbox_events(created_at) WHERE published_at IS NULL;

-- Successfully processed (valid, applied-or-recorded) webhook events only.
-- Rejected events live in payment_rejections and never consume an ID (I18).
CREATE TABLE payment_events (
    provider_event_id text PRIMARY KEY CHECK (length(provider_event_id) BETWEEN 1 AND 255),
    order_id          uuid NOT NULL REFERENCES orders(id),
    event_type        text NOT NULL CHECK (event_type = 'payment.succeeded'),
    amount            numeric(18,2) NOT NULL CHECK (amount > 0),
    payload_hash      text NOT NULL CHECK (payload_hash ~ '^[0-9a-f]{64}$'),
    outcome           text NOT NULL CHECK (outcome IN ('APPLIED','EXTRA_PAYMENT','LATE_PAYMENT_CANCELLED')),
    processed_at      timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (provider_event_id, order_id)
);
CREATE INDEX ix_payment_events_order ON payment_events(order_id);

-- One receipt per successful event; at most one applied per order (I09).
CREATE TABLE payment_receipts (
    id                uuid PRIMARY KEY,
    provider_event_id text NOT NULL UNIQUE,
    order_id          uuid NOT NULL,
    amount            numeric(18,2) NOT NULL CHECK (amount > 0),
    applied_to_order  boolean NOT NULL,
    paid_at           timestamptz NOT NULL DEFAULT clock_timestamp(),
    FOREIGN KEY (provider_event_id, order_id) REFERENCES payment_events(provider_event_id, order_id),
    UNIQUE (id, amount)
);
CREATE UNIQUE INDEX uq_applied_receipt ON payment_receipts(order_id) WHERE applied_to_order;
CREATE INDEX ix_payment_receipts_order ON payment_receipts(order_id);

-- One refund per receipt; amount equals the receipt amount (composite FK).
CREATE TABLE refunds (
    id              uuid PRIMARY KEY,
    receipt_id      uuid NOT NULL UNIQUE,
    amount          numeric(18,2) NOT NULL CHECK (amount > 0),
    idempotency_key text NOT NULL UNIQUE CHECK (length(idempotency_key) BETWEEN 1 AND 255),
    reason          text NOT NULL CHECK (reason IN ('EXTRA_PAYMENT','LATE_PAYMENT_CANCELLED','ORDER_CANCELLED')),
    state           text NOT NULL DEFAULT 'PENDING' CHECK (state IN ('PENDING','COMPLETED','FAILED_RETRY')),
    attempts        integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    created_at      timestamptz NOT NULL DEFAULT clock_timestamp(),
    completed_at    timestamptz NULL,
    CHECK ((state = 'COMPLETED') = (completed_at IS NOT NULL)),
    FOREIGN KEY (receipt_id, amount) REFERENCES payment_receipts(id, amount)
);

-- Audit only; not a dedup authority (I18). No unique constraints by design.
CREATE TABLE payment_rejections (
    id                uuid PRIMARY KEY,
    request_id        uuid NOT NULL,
    provider_event_id text NULL CHECK (provider_event_id IS NULL OR length(provider_event_id) <= 255),
    order_id          uuid NULL,
    reason            text NOT NULL CHECK (length(reason) BETWEEN 1 AND 64),
    body_sha256       text NULL CHECK (body_sha256 IS NULL OR body_sha256 ~ '^[0-9a-f]{64}$'),
    created_at        timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX ix_payment_rejections_event ON payment_rejections(provider_event_id) WHERE provider_event_id IS NOT NULL;
