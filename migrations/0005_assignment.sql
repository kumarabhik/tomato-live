-- 0005 assignment lifecycle (ROADMAP P1-11..P1-15, design §7.4, §8.2, §10).
-- Additive only: stop end reasons for the revoke/cancel history and the index
-- the offline-revocation scan uses. No existing row changes meaning.

-- Why a stop left the active plan. Inactive rows written before this
-- migration (none exist before accept, but upgrades must be safe) are
-- backfilled as COMPLETED.
ALTER TABLE route_stops ADD COLUMN end_reason text NULL
    CHECK (end_reason IN ('COMPLETED','CANCELLED','REVOKED'));
UPDATE route_stops SET end_reason = 'COMPLETED' WHERE NOT active AND end_reason IS NULL;
ALTER TABLE route_stops ADD CONSTRAINT stops_end_reason_iff_inactive CHECK (active = (end_reason IS NULL));

-- Offline-revocation scan (P1-15): ASSIGNED claims ordered by assignment age.
CREATE INDEX ix_claims_assigned_age ON slot_claims(assigned_at) WHERE state = 'ASSIGNED';
