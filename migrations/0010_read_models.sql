-- 0010: indexes for the role-scoped read APIs (frontend F2-02, ADR D40).
-- Additive only: no table, column, constraint or row changes. Every new read
-- is a bounded keyset page or a bounded time-window aggregate.

-- GET /api/orders as a restaurant: newest first within one restaurant.
CREATE INDEX IF NOT EXISTS ix_orders_restaurant_created ON orders(restaurant_id, created_at DESC, id DESC);
-- GET /api/orders as an admin (all orders, keyset newest first) and the
-- operations overview's created-in-window counts.
CREATE INDEX IF NOT EXISTS ix_orders_created ON orders(created_at DESC, id DESC);
-- GET /api/orders as a rider: the orders whose confirmed assignment is this
-- rider's (live ASSIGNED claim, or released DELIVERED), i.e. exactly the
-- orders order.Visible lets the rider read.
CREATE INDEX IF NOT EXISTS ix_claims_rider_confirmed ON slot_claims(rider_id, assigned_at DESC)
    WHERE state = 'ASSIGNED' OR release_reason = 'DELIVERED';
-- Operations overview: assignments and offers inside a time window.
CREATE INDEX IF NOT EXISTS ix_claims_assigned_at ON slot_claims(assigned_at) WHERE assigned_at IS NOT NULL;
CREATE INDEX IF NOT EXISTS ix_offers_created ON offers(created_at);
CREATE INDEX IF NOT EXISTS ix_route_proposals_created ON route_proposals(created_at);
-- Operations overview: current active orders, terminal events in a window,
-- wake events in a window and the dead-job total.
CREATE INDEX IF NOT EXISTS ix_orders_active ON orders(created_at) WHERE status NOT IN ('DELIVERED', 'CANCELLED');
CREATE INDEX IF NOT EXISTS ix_orders_delivered_at ON orders(delivered_at) WHERE delivered_at IS NOT NULL;
CREATE INDEX IF NOT EXISTS ix_orders_cancelled_at ON orders(cancelled_at) WHERE cancelled_at IS NOT NULL;
CREATE INDEX IF NOT EXISTS ix_wake_created ON wake_events(created_at);
CREATE INDEX IF NOT EXISTS ix_jobs_dead ON dispatch_jobs(updated_at) WHERE state = 'DEAD';
