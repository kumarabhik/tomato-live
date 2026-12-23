# Flags-on smoke runs (P4-04)

All runs: `scripts/p4/smoke_flags_on.sh` on the isolated project `tomato-p4-flags` with `FEATURE_RATE_LIMIT=true` and `FEATURE_SURGE=true` (heatmap implied), image `sha256:d54b9922d1dd`, backend `493ddc6`.

| Directory | M1–M7 smoke | Extra step | Note |
|---|---|---|---|
| `flags-on-smoke-run1/` | 122/122 | 60 **sequential** failed logins: 60 × 401, 0 × 429 | bcrypt paces one client below the 10/s login budget, so no 429 is correct |
| `flags-on-smoke-run2/` | 122/122 | 60 failed logins, 20 concurrent: 60 × 401, 0 × 429 | Throughput is still bcrypt-bound. 33 of 61 decisions were local, because the Redis deadline was missed under CPU saturation (ADR D35) |
| `flags-on-smoke-run3-cr-bug/` | 122/122 | offer-poll burst gave 60 × 400 | **Harness defect**: the token read on Windows kept a CR. Kept for the record; not a result |
| `flags-on-smoke/` (final) | 122/122 | one rider, 60 offer polls 20 at a time: **15 × 200, 45 × 429, `Retry-After: 1`** (all Redis); admin heatmap 401 without a token / 200 as admin; invariants all 0 | Login burst as in run 2 (38 of 61 local) |
