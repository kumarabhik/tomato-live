# Owner checklist: decisions that need your authorization

Everything else for publication is prepared and verified locally (`README.md` in this folder). Nothing has been published, deployed or provisioned. Each item needs an explicit yes, no or value from you. The order is the order in which they unblock each other.

## Publication

| # | Decision | Options and recommendation | Unblocks |
|---|---|---|---|
| 1 | **Create the public repository `tomato-live`** and name the GitHub account or organisation that owns it | yes, plus the account name | publishing (O5) |
| 2 | **Author email in the public history.** Your institutional address is the author, committer and tagger on all 109 commits and 3 tags | **E1** keep it (simplest; SHAs stay valid), or **E2** replace it with your GitHub noreply address in a separate publication copy (rehearsed; SHAs change and a map is added). Give the noreply address if E2 | step 2 of the procedure (`sanitization-proposal.md` §3) |
| 3 | **Local paths in evidence.** 242 Windows home-directory paths (user name) in 27 evidence files | **P1** forward redaction to `<home>` (recommended; one commit; history keeps the old versions; includes one line in Codex's `artifacts/codex/batch-11/FOODMATCH_SPEC.md`), or leave as is | step 1 of the procedure |
| 4 | **Licence: MIT**, and the copyright holder's name | approve MIT with a name, or choose another licence. Dependencies are compatible. The Unsplash photos stay under their own licence (`license-proposal.md`) | adding `LICENSE` and the 5 follow-up edits |
| 5 | **Fast-forward `integration/p1`** to the publication commit(s) and **create the final release tag** (proposed `v1.0.0`) on it | yes or no. The current baseline is `integration/p1` = `v1.0.0-rc2` (`0f4f342`) | the tag that gets published and deployed |
| 6 | **Enable GitHub Actions** on the new repository | yes or no (backend CI only; actions pinned by tag) | O6 |

## Deployment

| # | Decision | Options | Unblocks |
|---|---|---|---|
| 7 | **Hosting provider and cost** for two Linux VMs (evaluator: 2 vCPU / 2 GB minimum; demo: 4 vCPU / 4 GB) | name the provider and accept the cost; or deploy only the evaluator host | O1, O2, `docs/DEPLOY_RUNBOOK.md` §0 |
| 8 | **Domain and DNS names** for the evaluator host and the demo host | two host names under a domain you control | O3, TLS certificates |
| 9 | **Off-host backup storage** (object storage or a second machine) | choose a target; it may cost money | O11, nightly `pg_dump` copy |
| 10 | **Publish the live URLs** in the README and the submission | yes, after the public checks pass | O10 |

## Optional features (off unless you say yes)

| # | Decision | Options | Notes |
|---|---|---|---|
| 11 | **Live AI provider** for support questions | no (deterministic answers, the verified default); or yes on the demo host (recommended, because rate limiting is on there); or yes on the evaluator host too | needs a **dedicated API key with a monthly spend limit** from your provider account, and your consent to send customer questions and order facts to the provider (`DEPLOY_RUNBOOK.md` §C). No live call has been made yet |
| 12 | **OSRM map extract** for road-aware ETAs on the demo host | none (default); or a region extract you are licensed to use (OpenStreetMap: ODbL attribution) | O8 |

Not on this list, because they need no authorization or were already decided:
- screenshots stay in the history, as you instructed;
- source maps are disabled (done);
- the deployment runbook and the secure provider configuration are prepared (done);
- the secret scans are clean (done).
