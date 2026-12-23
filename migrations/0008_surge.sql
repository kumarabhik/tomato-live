-- 0008: optional surge-aware dispatch (P4-03, ADR D36). Additive index only.
-- The surge policy reads each candidate rider's latest reservation time
-- (idle-time fairness bonus); without this index that is a scan of
-- slot_claims per rider. Not used by the baseline (FEATURE_SURGE=false) path.
CREATE INDEX IF NOT EXISTS ix_claims_rider_reserved ON slot_claims(rider_id, reserved_at DESC);
