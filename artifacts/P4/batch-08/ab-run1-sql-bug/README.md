# A/B suite run 1: DB metrics lost to a harness defect

Every scenario in this run completed (simulator exit 0, 0 failed operations, 0 invariant violations). But `scripts/p4/ab_metrics.sql` failed in every run with `function round(double precision, integer) does not exist`: the Gini and Jain expressions used `^`, which returns double precision. `run_ab.sh` then removed each project, so the database-side A/B metrics for this run are gone. They were not reconstructed.

**Fixes:**
- The SQL now uses numeric arithmetic and `\set QUIET on`.
- `run_ab.sh` validates the JSON and **keeps the project** if it is invalid.
- The suite stops at the first failed run.

The suite was then rerun in `../ab/`. The simulator-side numbers from this run, such as client latencies and the time until every eligible order was delivered, are summarized in `SUMMARY.md` (generated). They are kept as a second sample of client-side variance; they are not the A/B result.
