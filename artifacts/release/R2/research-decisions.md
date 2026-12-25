# R2-09 Final optional research decisions

Nothing was implemented, trained or integrated in R2. This record keeps the owner's decisions and points to the preserved research.

## FoodMatch: keep the current production dispatch

- **Decision (owner, R2):** the previous experiments did not show an advantage over the existing dispatch. The production implementation stays as it is, and FoodMatch is not adopted.
- **Preserved, unchanged** (Codex's independent work, batch 11):
  - `artifacts/codex/batch-11/FOODMATCH_SPEC.md`
  - `artifacts/codex/batch-11/FOODMATCH_BENCHMARK.md`
  - `artifacts/codex/batch-11/foodmatch_experiments.py`
  - Claude's review: `artifacts/release/R1/foodmatch-review.md`, which also holds the optional offline-only proposal (an extra arm in the offline benchmark; never wired into dispatch).
- **Production dispatch unchanged:**
  - nearest eligible rider within the 2/5/10 km ladder;
  - explicit capacity slots and partial unique indexes;
  - optional surge policy and two-order batching behind their flags, off in the evaluator profile.

## LaDe: plan kept for an isolated final ML batch, not started

- **Decision (owner, R2):** keep the plan for a separate, isolated ML batch. Implement research-backed ETA methods independently, without copying unlicensed code. The existing ETA implementation stays authoritative. No implementation or training happened in R2.
- **What exists today:**
  - the batch-9 offline residual experiment on the public LaDe dataset (`scripts/research/lade_residual_eta.py`, aggregate results in `artifacts/P5/batch-09/ml/lade_residual_eta.json`);
  - the reasons it is research-only (`docs/WALKTHROUGH.md` §10): the median improved but p90/p95 got worse, parcel delivery does not transfer to food delivery, and the LaDe code repository has no licence.
- **Candidate methods for the future batch:**
  1. **LightGBM residual correction** on top of the deterministic route-plan ETA, so the model predicts only the error. Features come only from data the service records: `eta_predictions`, stop order, offer and pickup timings, location freshness.
  2. **Quantile regression for P50 and P90**, with pinball loss and a calibration check, so the customer promise can use P90 and the display P50.
  3. **Selected FDNET-inspired ideas**: separating the route-time and stop/handover-time components, and context features available at prediction time. Reimplemented from the paper's description only.
- **Entry conditions for that batch** (from the batch-9 findings):
  - in-domain outcomes, meaning real food-delivery completions rather than only simulator runs;
  - a time-based split;
  - acceptance judged on **tail error (p90/p95) and bias**, not only MAE;
  - the deterministic ETA stays the fallback and the default;
  - any learned model ships behind a flag, off in the evaluator profile.
- **Licensing:**
  - Datasets only under their published terms.
  - No code from repositories without a licence.
  - LightGBM is MIT-licensed; adding it would be a new dependency, recorded in the notices at that time.
