# Independent FoodMatch-inspired experiments

Executed with:

```text
python artifacts/codex/batch-11/foodmatch_experiments.py
```

Observed exit code: `0`. Python `3.11.9`; SciPy `1.17.1`; solver:
`scipy.optimize.linear_sum_assignment`. These are deterministic synthetic
experiments, not evaluator, production, PostgreSQL/Redis or FoodMatch-dataset
benchmarks.

## Candidate pruning

Snapshot: 24 orders, 64 riders, seeds `20261224` and `20261225`; the second
snapshot deliberately puts invalid/full or wrong-heading riders closest to one
order. Route feasibility uses capacity, a heading compatibility predicate and
a 95-distance route limit. The baseline evaluates every rider in a 100-distance
geospatial radius. Sparse evaluates the first eight distance-ranked riders.
Route-aware filtering applies capacity and heading checks before route cost.

| snapshot | baseline candidates/routes | sparse candidates/routes | filtered candidates/routes | feasible pairs | sparse missed |
|---|---:|---:|---:|---:|---:|
| normal | 1322 / 1322 | 192 / 192 | 792 / 792 | 574 | 444 |
| adversarial | 1443 / 1443 | 192 / 192 | 811 / 811 | 627 | 530 |

The sparse top-K arm reduced route evaluations by about 85%, but missed 444/574
and 530/627 feasible rider-order pairs in these snapshots. Its apparent cost
advantage is therefore not an assignment-quality improvement: it evaluated a
small biased subset. The route-aware filter reduced route evaluations by about
40% while retaining the baseline feasible set under this synthetic predicate.
The experiment demonstrates why a fixed K cannot be called exact without a
valid lower-bound stopping condition.

## Backlog matching

Five deterministic snapshots (`20261224` through `20261228`) used 16 ready
orders and 16 riders. Compared strategies were FIFO nearest, minimum-cost
linear assignment, age-aware linear assignment, and a deliberately small
batch-affinity adjustment. Averaged over the five snapshots:

| strategy | mean route proxy |
|---|---:|
| FIFO nearest | 71.3004 |
| minimum cost | 65.0400 |
| age-aware | 65.0400 |
| batch-aware | approximately 65.2395 |

In this balanced static workload, minimum-cost matching improved the route
proxy by about 8.8% versus FIFO. Age-aware and minimum-cost were identical in
the sampled cases because all orders could be matched and the age term did not
change the selected permutation. The batch-affinity adjustment slightly
worsened route cost; it does not justify production adoption.

## The seven-minute question

The same snapshots were run immediately and with an explicit fixed 420-second
dispatch delay. Minimum-cost mean wait changed from `305.3471` seconds to
`725.3471` seconds: exactly `420` seconds. All five delayed snapshots had 16/16
deadline violations under the synthetic 240-second wait threshold, while the
immediate runs had 47/80. This isolates a fixed buffering delay as a direct
cause of the seven-minute effect in this experiment; it does not establish
that the historical simulator used the same configuration.

## Recommendation

- Sparse top-K candidate pruning: **REJECT** as an exact production shortcut;
  **EXPERIMENTAL** only with a proven lower-bound cutoff and recall telemetry.
- Route-aware prefilter: **EXPERIMENTAL**. It reduced route evaluations in the
  synthetic snapshots, but needs real route-model validation and must preserve
  evaluator cohort semantics.
- Minimum-cost backlog assignment: **DEFER**. The synthetic route benefit is
  measurable, but no production dispatch change is authorized and the sample
  lacks durable claims, capacity races, real road costs and tail-delay load.
- Fixed seven-minute buffering: **REJECT** as a default. The isolated run
  shows the delay transfers one-for-one into waiting time.
- Batch-affinity adjustment: **REJECT** for now; it had no measured benefit.

No production dispatch code was modified. No LaDe training was started.
