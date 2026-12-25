# R2-07 Publication readiness review

**Scope:** the repository as it would be pushed, meaning the `release/r2` history (it contains `integration/p1` and `v1.0.0-rc1`).
**Status:** ready to publish **once the owner decides the items in §2**. Nothing has been pushed or published, and no history has been rewritten.

## 1. Findings

| Area | Finding | Assessment / action |
|---|---|---|
| **Repository size** | HEAD tree: 1 808 files, 73.4 MiB. 210 PNG screenshots are 61.7 MiB of that (F2 48.3 MiB, F1 9.0 MiB, including byte-identical F1/F2 copies). All history reachable from HEAD: 2 016 unique blobs, 74.1 MiB uncompressed. Largest file 1.2 MiB | Well within GitHub limits (100 MB per file, and the recommended repository size). No action needed. Optionally, remove duplicate F1 screenshots in a normal commit later. History keeps them; that is acceptable, and **no history rewrite** is proposed |
| **Frontend screenshots** | Generated from the real UI against demo cohorts. They show synthetic actor UUIDs and demo data only: no tokens, secrets or real people. Playwright regenerates them, and the tracked set is restored after every run | Keep. README links the F2/F3 sets |
| **Required evidence** | `artifacts/` (68 MiB, mostly screenshots) holds gate outputs per batch and release, with secrets described in words, passwords redacted (`***`) and tokens never printed | Keep. It is the evidence the brief's "Engineering" score and AGENTS.md require |
| **Local paths in evidence** | About 16 tracked evidence files under `artifacts/` (F1–F3, R1, codex batch-11) contain absolute Windows paths that include the local user folder name. R2 evidence was written with `<scratch>` placeholders instead | Low sensitivity: a folder name, not a credential. It stays in history either way, and rewriting needs authorization. Owner may accept it, or ask for a normal commit that replaces the paths in the current tree |
| **Author identity** | All 106 commits share one author name and one **personal email address (not a GitHub noreply address)**. Publishing makes that address public | **Owner decision (§2).** Changing it means rewriting history (e.g. `git filter-repo --mailmap`), which is not authorized. GitHub's "Block command line pushes that expose my email" setting would reject the push as-is |
| **Dependency notices** | `THIRD_PARTY_NOTICES.md` plus `LICENSES/third-party/` cover all 15 direct Go modules and the frontend's runtime packages. Licences were checked in R1 (`artifacts/release/R1/dependencies.md`, `gate/18`). No copyleft code is vendored. The OSRM/VROOM images are used as separate services, not linked | Complete |
| **Project licence** | No root `LICENSE` file | **Owner decision.** Without one, the code is "all rights reserved" even in a public repository. Candidates and their implications are in `artifacts/release/R1/dependencies.md` |
| **Git history** | 106 commits on a linear history. No force pushes, no rewritten commits; commit dates are genuine | Do not alter dates. The brief's "created after the brief unlocks" refers to the GitHub repository creation, which will be the day the owner creates it |
| **Secret scans** | `gate/28-secret-scans.txt`: tracked-file pattern scan, a history scan of all refs, and an exact-value check of every R2 rehearsal secret (database passwords, JWT keys, demo webhook secret, admin password) | Clean. Every hit is classified there; there is no real credential |
| **`.gitignore`** | Ignores `.env`, `*.env` (except `*.env.example`), `deploy/.env`, build output, `node_modules/`, `dist/`, Playwright output, `.e2e/` and `*.local` | Adequate. `frontend/dist` is built on the server (DEPLOYMENT §4), not committed |
| **GitHub Actions** | `.github/workflows/ci.yml`: gofmt, vet, unit, integration (PostgreSQL 17 + Redis services), `-race` integration, the critical concurrency set ×5, Redocly lint, image build. It uses only a throwaway CI service password and no repository secrets. **It has never run on GitHub**, because there is no repository | Works without secrets. Gaps: (a) no frontend job (vitest, build); (b) actions pinned by tag, not commit SHA; (c) a few dispatch tests use 700 ms test-only TTLs and failed on a loaded host in R1 (an isolated rerun passed), so shared runners may be slow. Recommended after the push, not changed in R2 |
| **README.md** | Evaluator-oriented: contract table, run instructions for both profiles, measured results labelled as such, screenshots, known limitations. Updated in R2 for the brief, D44, backup/rollback and M7 | Synced with behaviour |
| **OpenAPI** | `api/openapi.json` is served at `/openapi.json` and rendered at `/docs`. Every brief route is documented (checked live in `gate/07`). The webhook description notes either hex case (D44). The route-table test in `internal/transport/http/openapi_test.go` passes | Synced |
| **Setup and demo instructions** | README "Run it", `docs/DEPLOYMENT.md` (VM bootstrap, profiles A and B, secrets, backup/restore, rollback), `docs/RELEASE_PROFILES.md`, `docs/WALKTHROUGH.md` | Complete for a Linux VM with Docker Compose |
| **Sensitive test artifacts** | No `.env`, dump, key, token or HAR file is tracked. The R2 backup dump and rehearsal env files live only in a scratch directory outside the repository | Nothing to remove |

## 2. Owner decisions needed before publishing

1. **Repository name and owner account.** Visibility must be public (brief).
2. **Project licence.**
3. **Author email.** Publish as-is, or authorize a mailmap history rewrite to a noreply address. That rewrite changes every SHA, including `v1.0.0-rc1`.
4. **Local paths in evidence:** accept, or request a tree-only cleanup commit.
5. **Hosting provider** (DEPLOYMENT §2, O1–O4) and DNS names for the evaluator and demo hosts.
6. **Optional:** an AI provider key (O7) and a licensed OSRM extract (O8).

## 3. Publication steps, once approved (not executed)

```sh
git remote add origin git@github.com:<owner>/<repo>.git
git push origin integration/p1:main        # fast-forward only; no --force
git push origin v1.0.0-rc1 v1.0.0-rc2      # the R2 tag only after approval of the R2 candidate
```

Then enable Actions, check the first CI run, and add the public URLs to the README once a deployment is verified.
