# Research and open-source references (Batch 9 / P5 audit)

**Status:** audit record, written 2026-12-23 and timeboxed.

**Method:**
- Each repository was lazily cloned (blobless) at the commit below into a scratch directory outside the repository.
- The license file was read where one exists. The license was also cross-checked with GitHub's license metadata (`gh api repos/<r> --jq .license.spdx_id`).
- The named source paths were located in the tree. Only the named files were read; this is not a full code review.
- **No upstream source code was copied into Tomato Live.** "Adapted" below means an idea re-implemented in our own code.

**Verdicts:**
- **Adopted:** used as-is, as an engine or import.
- **Adapted:** idea re-implemented.
- **Benchmark-only:** used to evaluate, not shipped.
- **Rejected:** not used, with the reason given.

| # | Repository | Commit (date) | License (evidence) | Relevant paths / functions | Capability | Verdict |
|---|---|---|---|---|---|---|
| 1 | idea-iitd/FoodMatch | `3270e03` (2021-03-27) | **None.** No license file; GitHub reports none. All rights reserved by default | `GrubHub/include/mdrp_assignment.cpp`, `vehicle_assignment.cpp`, `hungarian*.cpp`, `dsu.cpp` (batching by union-find), `Swiggy/hl/*` (hub labelling) | Accumulation-window batching plus Hungarian matching for meal delivery (Joshi et al., "FoodMatch", VLDB 2021) | **Benchmark-only (idea).** A 30 s windowed greedy variant, written by us, is arm D of the Batch 9 benchmark. Not integrated: it needs a fixed accumulation delay and a global batch step (see below). **No code read beyond file names and no code used.** |
| 2 | VROOM-Project/vroom | `3408457` (2026-12-09); release v1.15.0 tag `43dd7d0b8b56` | BSD-2-Clause (`LICENSE`, Copyright (c) 2015-2025 Julien Coupey) | `docs/API.md` (shipments, jobs with `delivery`, `capacity`, `time_windows`, custom `matrices`, `priority`, open routes) | VRP solver | **Adopted (engine).** Unmodified `ghcr.io/vroom-project/vroom-docker:v1.15.0`, an optional `BATCHING_ENGINE=vroom`. Our own client is `internal/infrastructure/vroom`. Agreement test on 200 problems: 0 feasibility disagreements |
| 3 | VROOM-Project/vroom-express (in the image) | v0.12.0 (as packaged) | BSD-2-Clause (GitHub metadata) | HTTP wrapper `POST /` | HTTP front end for VROOM | **Adopted (engine, unmodified).** It has no per-request time limit, so our client enforces the timeout |
| 4 | google/or-tools | `2c61db3` (2026-12-23) | Apache-2.0 (`LICENSE`) | `ortools/routing/samples/vrp_pickup_delivery*.{cc,py}` (precedence, FIFO/LIFO pickup-delivery) | General VRP and CP-SAT | **Rejected for integration.** It needs a C++ or Python runtime or cgo; our 2–3-order problems are solved exactly by enumeration in under 1 ms. A possible offline reference for larger problems (future work) |
| 5 | grubhub/mdrplib | `a3eca9c` (2018-02-28) | **None** (no license file; GitHub reports none) | `public_instances/*` (240 MDRP instances), `MDRP_code/compute_performance_summary.py`, `MDRPInstances.pdf` | Meal Delivery Routing Problem test instances and evaluator (Reyes et al.) | **Rejected for use in this batch.** There is no license grant for the instance data or the evaluator, so we neither redistributed nor ran it. The paper's instance description is cited only as background. Our benchmark uses seeded synthetic instances instead |
| 6 | sebastian-quintero/mdrp-sim | `9465668` (2020-12-18) | **None** (no license file; GitHub reports none) | `actors/dispatcher.py`, `actors/courier.py`, `actors/world.py` | Python agent-based MDRP simulator | **Rejected** (unlicensed). Design idea only: a simulation where couriers follow their own route, which our offline harness does (`internal/application/dispatch/batchbench_test.go`) |
| 7 | reinterpretcat/vrp | `e49bee0` (2026-09-21) | Apache-2.0 (`LICENSE`, `Cargo.toml license = "Apache-2.0"`) | `vrp-core`, `vrp-pragmatic` (pickup-delivery jobs, time windows), `rosomaxa` (metaheuristic) | Rust VRP solver library and CLI | **Rejected** for now. A second solver engine adds a runtime without benefit at our problem size; VROOM already covers the "external solver" path. Recorded as an alternative |
| 8 | graphhopper/jsprit | `da13281` (2026-11-19) | Apache-2.0 (`LICENSE.md`, `NOTICE.md`) | `jsprit-core/.../recreate/ShipmentInsertionCalculator.java`, `module/RuinAndRecreateModule.java` | Java VRP (ruin and recreate) | **Rejected** (JVM runtime). The insertion-only heuristic for more than 6 stops (`domain/batch` `insertions`) is the standard cheapest-insertion idea, not jsprit code |
| 9 | traccar/traccar | `fa9e6b2` (2026-12-22) | Apache-2.0 (`LICENSE.txt`) | `handler/FilterHandler.java` (`filterInvalid`, `filterZero`, `filterDuplicate`, `filterOutdated`, `filterFuture`, `filterPast`, `filterAccuracy`, `filterApproximate`, `filterStatic`, `filterDistance`, `filterMaxSpeed`, `filterMinPeriod`, `filterDailyLimit`); `session/ConnectionManager.java` | GPS position quality and session liveness | **Adapted (ideas, earlier batches)** and **no new adoption** in Batch 9. See "Traccar review" below |
| 10 | fleetbase/fleetops | `dc21be2` (2026-12-23) | **AGPL-3.0** (`LICENSE.md`) | `server/src/Orchestration/OrchestrationEngineRegistry.php` (`allocateWithFallback`), `Engines/VroomOrchestrationEngine.php`, `Engines/GreedyOrchestrationEngine.php` (inspected in Batch 4 at `a70247e`) | Order orchestration with solver engines and fallback | **Reference only.** We use the concept "optional engine with automatic fallback and the engine recorded" (`application/batching.Policy`, `route_proposals.engine`). No code was read into or copied into the repository; the AGPL obligations therefore do not arise |
| 11 | wenhaomin/LaDe (code) | `4d64660` (2026-11-08) | **None** (no license file; GitHub reports none) | `route_prediction/algorithm/*` (DeepRoute, Graph2Route, …) | Route and ETA prediction models for parcels | **Rejected** (unlicensed code; neural models are out of scope) |
| 12 | Cainiao-AI/LaDe (Hugging Face dataset) | revision `be2cec0` (2024-05-07) | Card metadata `license: apache-2.0`. The card text also says it "can be used for research purposes" | `delivery/delivery_jl.csv` (sha256 `12e2cf46…6e73`) | 10.7 M last-mile parcel records | **Benchmark-only.** Used for offline ETA experiments (`artifacts/P5/batch-09/ml/`, `artifacts/ml/`; Yantai `delivery_yt.csv` as a fresh holdout in ML batch 02; no model adopted). No data is redistributed; only aggregate metrics are committed. Not integrated |

## Why FoodMatch-style backlog matching is not integrated (P5-04)

The Batch 9 benchmark (`artifacts/P5/batch-09/benchmark/`) ran a 30 s accumulate-then-match arm.

- **What it gained:** it gave the lowest km per order in every scenario, and lower lateness under saturation.
- **What it cost:** a mean ready→assigned delay of 427 s in the dense scenario, versus 5 s for immediate route-aware dispatch.
- **Design conflict:** the design dispatches each order through its own durable job with one exclusive 30 s offer. A global matching round would either:
  - hold orders back by a fixed window (the brief rules out a fixed global delay), or
  - reserve several offers at once and race them against per-order jobs.
- **Backlog only appears at saturation.** That is exactly when the benchmark shows that route-aware ranking stops helping.

P5-04 therefore stays **documented future work**:
- Backlog-only (orders older than the age guard, with no free slot).
- Bounded time.
- Revalidated through the same reservation transaction.

## Traccar review (P5 item 7)

| Traccar filter / behaviour | Tomato Live today | Decision |
|---|---|---|
| `filterInvalid` (out-of-range coordinates) | Strict validation of `lat` and `lng` ranges, `accuracy` 0–100000, `speed_mps` 0–100, `heading` 0–360 (`application/location`) | Already covered |
| `filterAccuracy` | `LOCATION_MAX_ACCURACY_M` (default 100 m): a poor fix is a heartbeat only (ADR D29) | Already covered (adapted in Batch 5) |
| `filterDuplicate` / `filterOutdated` / `filterPast` | Per-session monotone `seq` with fail-closed recovery (`STALE_SEQUENCE`); session epochs reject old tokens (`STALE_SESSION`); stale after 60 s | Covered by stronger, durable rules |
| `filterFuture` | Server arrival time is authoritative; client timestamps are not trusted | Not needed |
| `filterZero` (0,0) | Accepted as a valid coordinate | **Not adopted.** The evaluator may place riders anywhere, and (0,0) is a legal coordinate on the legacy API |
| `filterMaxSpeed` / `filterDistance` (implausible jump) | Not filtered | **Not adopted.** The evaluator's legacy pings legitimately "teleport" riders between scenario positions. A jump filter would have to be off in eval mode and strict-mode only. Low value against its risk this late |
| `ConnectionManager` idle → UNKNOWN | Missing presence is `UNKNOWN`, never revoked; OFFLINE only after the 60 s rule (and auto-revoke only after the 600 s grace) | Kept as is: the brief's 60 s semantics take precedence |

Nothing in Batch 9 replaces Redis GEO, session epochs, fail-closed sequences, the 60 s offline rule or the legacy location API.

## Citations

- Joshi, M., Singh, A., Ranu, S., Bagchi, A., Karia, P., Kala, P. "FoodMatch: Batching and Matching for Food Delivery in Dynamic Road Networks." VLDB / ACM TSAS (2021/2022).
- Reyes, D., Erera, A., Savelsbergh, M., Sahasrabudhe, S., O'Neil, R. "The Meal Delivery Routing Problem." Optimization Online (2018).
- Coupey, J., Nicod, J.-M., Varnier, C. "VROOM: Vehicle Routing Open-source Optimization Machine." https://github.com/VROOM-Project/vroom
- Wu, L., et al. "LaDe: The First Comprehensive Last-mile Delivery Dataset from Industry." arXiv:2306.10675 (2023).

## Codex batch-08 independent research (verbatim from `codex/batch-08` @ `78e1a18`)

Kept unchanged when merging; heading levels shifted by one. It agrees with the audit above on every commit and license. Note: its line "Existing `spikes/vroom/batch07` is the only Tomato reuse" predates batch 9, which adds an optional VROOM engine (ADR D38) while that spike stays isolated.

### Independent research references

This file records the source-level research performed by Codex batch 08. It is
not a production dependency decision. Exact revisions, license obligations and
the distinction between code reuse and algorithm reference are recorded in
`artifacts/codex/batch-08/CODEX-73-84-REPORT.md`.

#### Sources

- FoodMatch: https://github.com/idea-iitd/FoodMatch at
  `3270e0319e88c88134f9bb0100c41a024c2345ad`; paper:
  https://arxiv.org/abs/2008.12905. No root license was found in the checkout;
  do not copy source without permission.
- OR-Tools: https://github.com/google/or-tools at
  `2c61db315f4f5ad2ac2aed73abc1daabedfdedaf`; Apache-2.0.
- VROOM: https://github.com/VROOM-Project/vroom at
  `3408457e6aab65448edfe74ee575255279869401`; BSD-2-Clause. Existing
  `spikes/vroom/batch07` is the only Tomato reuse and remains isolated.
- MDRP library: https://github.com/grubhub/mdrplib at
  `a3eca9c56fb70e2bf10768f45c99020a6b8b8e84`; public instances and evaluator;
  confirm data terms before redistribution.
- MDRP simulator: https://github.com/sebastian-quintero/mdrp-sim at
  `94656681006f7bbc32b2f1970e288944c52d308a`; reference simulator only.
- Rust VRP: https://github.com/reinterpretcat/vrp at
  `e49bee0eccb9d732d0e020d7f9bbbb378e2de2bc`; no Tomato integration.
- jsprit: https://github.com/graphhopper/jsprit at
  `da13281b178f0c3c128763a718d87674db53fd6a`; Apache-2.0 core with NOTICE and
  dependency obligations.
- Traccar: https://github.com/traccar/traccar at
  `fa9e6b2b173216882dda9a062cc4447c8bae5b30`; Apache-2.0 reference code.
- Fleet-Ops: https://github.com/fleetbase/fleetops at
  `dc21be29038f15722169a57e8e131cff450d992e`; AGPL-3.0-or-later, no direct
  source incorporation recommended.
- LaDe code: https://github.com/wenhaomin/LaDe at
  `4d64660aa0c49c7dc9cf627411743faac7753e6f`; parcel-delivery research code.
- LaDe dataset: https://huggingface.co/datasets/Cainiao-AI/LaDe; dataset card
  reports an Apache-2.0 label but also requires reading its dataset terms before
  use. It is parcel delivery, not Tomato food-delivery traffic.

### Batch 9 independent audit

The Batch 9 audit re-ran the production batching policy benchmark and the real
VROOM agreement path. It found no new reusable source: FoodMatch remains
benchmark-only due to the absent license grant, and LaDe remains a
parcel-delivery research dataset/codebase that is not integrated. Metrics and
domain-transfer limitations are recorded in
`artifacts/codex/batch-09/CODEX-85-97-REPORT.md`.


## Frontend F3 (2026-12-24): showcase research page; no new research

- **No new repositories or papers were read for F3, and no new experiment was run.** No LaDe training, no FoodMatch change.
- **The public `/showcase/research` page restates the verdicts above.** It keeps three groups apart: software that runs, ideas that were adapted, and references that were only read.
- **Wording rules on that page:**
  - **FoodMatch:** the published results are the authors' (Joshi et al., VLDB 2021), not ours. Our arm D is our own 30 s windowed variant in an offline benchmark.
  - **Grubhub MDRP:** background only. The instances and evaluator have no license grant and were not run.
  - **Traccar:** ideas adapted in earlier batches.
  - **Fleetbase Fleet-Ops:** AGPL. Only the "engine with fallback" concept, no code.
  - **Cainiao LaDe:** an offline research experiment. No model is deployed or used at runtime.
- **The engineering evidence page (`/showcase/engineering`)** labels each recorded result by class: historical measurement, synthetic benchmark, independent verification, research only or projection. It presents 50 000 orders/day only as a projection.

## ML batches 01–02 and closure (2026-12-25 … 26): LaDe ETA experiments; no new literature

- **No new literature was read.** The owner supplied the training specification. FDNET and M2G4RTP were not implemented (ML-09 deferred).
- **Data used.** `delivery/delivery_jl.csv` (sha256 `12e2cf46…6e73`) and, as a fresh holdout, `delivery/delivery_yt.csv` (sha256 `aa5bca7f…f5a7ad`).
  - Both come from the same pinned revision `be2cec0` and the same Apache-2.0 card (research use).
  - Both stayed outside the repository. No raw data, snapshots or model weights are committed or redistributed; only aggregate metrics and hashes are.
- **Code used.** Our own scripts (`scripts/research/lade_*.py`), with scikit-learn and LightGBM 4.7.0 (MIT). No LaDe code was used: that repository is unlicensed.
- **Outcome.**
  - The selected LightGBM model improved MAE by 6.8% on the Yantai holdout and by 0.8% on the previously examined Jilin benchmark, which is below the frozen 5% gate. The quantile model failed its calibration gate.
  - **No model was adopted.** Tomato Live keeps the deterministic ETA.
  - Evidence: `artifacts/ml/RESEARCH_CLOSURE.md`, `artifacts/ml/batch-02/BENCHMARK.md`, `MODEL_CARD.md`.
- **Wording rules (unchanged).** Published LaDe work is the authors'. Our numbers are offline parcel-delivery experiments and do not transfer to food delivery.
