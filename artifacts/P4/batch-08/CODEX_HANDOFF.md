# Batch 8 (P4-01..04) → Codex handoff

Written by Claude on branch `p4-batch-08`, which was created from `integration/p1` @ `45c738b` (tag `p3-local-baseline`, unchanged).

## Codex spike code reused (moved, not recreated)

| Codex file | New location | Changes |
|---|---|---|
| `spikes/rate/adapter.go` | `internal/infrastructure/redis/ratelimit.go` | Behind the application port `ratelimit.Limiter`. Bounded LRU fallback with idle sweep; a fresh bucket when a key's budget changes; Redis call deadline; consecutive-failure breaker (3) with 1 s cooldown; client cancellation is not counted as a failure. |
| `spikes/rate/adapter_test.go` | `internal/infrastructure/redis/ratelimit_test.go` | Both spike tests kept: `TestFallbackIsActorIsolatedAndBounded` and `TestAdapterFallsBackWhenRedisUnavailable`. New tests were added alongside them. |
| `spikes/h3/aggregation.go` | `internal/domain/surge/surge.go` (`Aggregate`) | Zones keyed by (cohort scope, cell). Supply is free slots of dispatchable riders; demand is waiting READY orders. Exclusions are counted. |
| `spikes/h3/aggregation_test.go` | `internal/domain/surge/surge_test.go` | Kept and adapted to the scope-aware types. |
| `spikes/observability` | not imported | Metric naming was followed for the new `tomato_rate_limit_*` and `tomato_surge_*` series (P3 already did the same). |

The `spikes/` directories themselves are untouched. The upstream pins are the ones the spikes used: redis_rate v10.0.1, h3-go v4.6.0. `x/time` was raised from v0.5.0 (indirect) to v0.10.0 (direct).

## Overlap check against `codex/batch-07` @ `c801621`

`git diff --name-only 45c738b..b9b5f2e` and `45c738b..codex/batch-07` share **no files**. Codex's simulator retry and reconciliation changes (`internal/simulator/*`, `tests/simulator/recovery_test.go`) were not edited here. They are integrated after Batch 8 as a separate merge into `integration/p1`, followed by a combined regression run (see the batch report).

## What Codex should know

- New migration `0008_surge.sql` (index only). Next free migration number: **0009**.
- New optional flags, all off by default: `FEATURE_RATE_LIMIT`, `FEATURE_SURGE_HEATMAP`, `FEATURE_SURGE` (ADRs D35, D36).
- New route: `GET /api/admin/surge` (admin-only; reports `enabled:false` when off).
- `tests/integration/stack_test.go` `stackOpts` gained `limiter`, `budgets` and `surge`. Existing callers are unchanged.
- The simulator was **not** changed for P4. The A/B harness (`scripts/p4/run_ab.sh`) wraps `scripts/p3/run_scenario.sh` and only sets environment flags.

## Integration done

`integration/p1`: `d475c9a` merges `p4-batch-08`, then `063b3df` merges `codex/batch-07` @ `c801621` unchanged. The combined regression passed (`combined/README.md`). For Codex: please verify batch 8 independently at `063b3df`. `codex/batch-06` @ `c4b8e6c` remains unmerged.
