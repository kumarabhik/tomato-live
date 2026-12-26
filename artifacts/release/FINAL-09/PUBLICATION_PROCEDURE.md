# FINAL-09 publication procedure: `kumarabhik/tomato-live`

**Status: prepared, not run.** No repository has been created and nothing has been pushed. Every step marked **[owner]** needs your explicit approval first. Run the steps in order. The original repository stays untouched apart from the forward commits in steps 1 and 2. No other branch is pushed, and nothing is ever force-pushed (the target is new and empty).

Scope:
- branch `release/publication-final`, pushed as `main`. It contains every verified backend, frontend, AI and research commit: all local branches except `codex/batch-06` (simulator conflict) and `infra/codex-simulator` (superseded), as recorded in D50;
- the tags chosen in `SANITIZATION_OPTIONS.md` §3.

Placeholders: `<repo>` = `C:/Users/<you>/Downloads/XOXO/Accio-plan-ai` (this worktree); `<noreply>` = your GitHub noreply address.

## Step 0. Create the empty public repository [owner]

In the GitHub web UI, or with `gh` signed in as `kumarabhik`:

```sh
gh repo create kumarabhik/tomato-live --public --description "Tomato Live: food-delivery dispatch backend (Go, PostgreSQL, Redis)" --disable-wiki
```

Don't initialise it with a README, licence or .gitignore: the push needs an empty repository.

## Step 1. Paths: P1 forward redaction, only if you chose P1 [owner]

```sh
cd <repo> && git switch release/publication-final
python -I artifacts/release/PUB/tools/redact_local_paths.py . --apply
git checkout -- artifacts/release/final-candidate/tools/pubscan_final.py   # detection patterns, not paths
# "P1 except Codex": also  git checkout -- artifacts/codex/batch-11/FOODMATCH_SPEC.md
git diff --stat            # expect 27 files (26 with the Codex exception)
git commit -am "PUB: redact local machine paths in evidence (forward only)"
```

## Step 2. Final tag [owner]

After the FINAL-09 preparation commit (and P1, if chosen):

```sh
git tag -a v1.1.0 -m "Tomato Live v1.1.0: application identical to v1.1.0-rc1 (8034112); adds the MIT licence, public smoke harness and CI frontend job" HEAD
```

Existing tags are never moved.

## Step 3. Pre-push verification (no approval needed; changes nothing)

```sh
python -I artifacts/release/final-candidate/tools/pubscan_final.py . v1.1.0 \
  <main checkout>/deploy/.env <other local secret env files>
git ls-files | grep -E '(^|/)\.env$|prod\.env$|stack\.env$|\.pem$|\.key$' || echo "no private config tracked"
```

Expected:
- `exact-value hits in blobs: 0`;
- no `groq_key`, `anthropic_key` or `whsec_non_test` paths;
- no model weights and no LaDe raw CSVs;
- `private_windows_path` 0 in the tree if P1 was applied.

## Step 4a. E1: push the history as it is [owner]

```sh
cd .. && git clone --no-local --single-branch --branch release/publication-final <repo> tomato-live-pub && cd tomato-live-pub
git branch -m release/publication-final main
git remote set-url origin https://github.com/kumarabhik/tomato-live.git
git config user.email <noreply>          # future commits only
git push origin main
git push origin v1.1.0 v1.1.0-rc1        # plus v1.0.0-rc1 v1.0.0-rc2 if chosen
```

## Step 4b. E2: rewrite the email in the publication clone only [owner]

Run this instead of 4a. It was rehearsed on this scope with a placeholder address (`rehearsal/e2-rehearsal.txt`).

```sh
cd .. && git clone --no-local --single-branch --branch release/publication-final <repo> tomato-live-pub && cd tomato-live-pub
OLD=$(git log -1 --format=%ae); NEW='<noreply>'
git log --format=%H > ../old-shas.txt
for t in $(git tag); do git for-each-ref --format='%(taggerdate:raw)' "refs/tags/$t" > "../tagdate-$t"; done
FILTER_BRANCH_SQUELCH_WARNING=1 git filter-branch --env-filter "
  [ \"\$GIT_AUTHOR_EMAIL\" = '$OLD' ] && GIT_AUTHOR_EMAIL='$NEW'
  [ \"\$GIT_COMMITTER_EMAIL\" = '$OLD' ] && GIT_COMMITTER_EMAIL='$NEW'
  true" --tag-name-filter cat -- --all
for t in $(git tag); do                     # recreate each tag: new tagger email, ORIGINAL tagger date
  c=$(git rev-parse "$t^{commit}"); git cat-file -p "$t" | sed '1,/^$/d' > ../tagmsg
  GIT_COMMITTER_NAME="Abhishek Kumar" GIT_COMMITTER_EMAIL="$NEW" GIT_COMMITTER_DATE="$(cat ../tagdate-$t)" \
    git tag -f -a "$t" -F ../tagmsg "$c"
done
git for-each-ref --format='%(refname)' refs/original refs/remotes | xargs -r -n1 git update-ref -d
git branch -m release/publication-final main
paste -d' ' ../old-shas.txt <(git log --format=%H main) > ../map
{ echo "# History map"; echo
  echo "The public history was rewritten only to replace the author email; trees, dates and messages are unchanged. Commit SHAs quoted in docs and evidence refer to the original history and map to these public commits:"; echo
  echo '| original | public |'; echo '|---|---|'
  awk '{print "| " substr($1,1,7) " | " substr($2,1,7) " |"}' ../map; } > docs/HISTORY_MAP.md
git add docs/HISTORY_MAP.md
GIT_AUTHOR_EMAIL="$NEW" GIT_COMMITTER_EMAIL="$NEW" git commit -m "Add history map (original -> public commit SHAs)"
git reflog expire --expire=now --all && git gc --prune=now
git cat-file --batch-all-objects --batch | grep -a -c -F "$OLD"     # must print 0
git config user.email "$NEW"
git remote add origin https://github.com/kumarabhik/tomato-live.git
git push origin main
git push origin v1.1.0 v1.1.0-rc1        # plus v1.0.0-rc1 v1.0.0-rc2 if chosen
```

The `v1.1.0` tag points at the commit before `HISTORY_MAP.md`. That is intended: the tag marks the release tree, and the map is documentation added afterwards.

## Step 5. GitHub Actions [owner: item 6 of the owner checklist]

Actions are enabled by default on a new public repository. The first push triggers `.github/workflows/ci.yml`:
- the backend job: gofmt, vet, unit, integration with PostgreSQL 17 and Redis 7.4 service containers, race, concurrency ×5 with the full `make concurrency` set, Redocly, compose and script syntax, image build;
- the frontend job: vitest, build without source maps, licences, bundle secret scan.

```sh
gh run list -R kumarabhik/tomato-live --limit 3
gh run watch -R kumarabhik/tomato-live <run id> --exit-status
```

FINAL-09 needs a green run on the pushed `main`; record its URL. The workflow passes actionlint. No job in it has run on GitHub yet: locally each step passed on the same tree (`artifacts/release/final-candidate/gate/`), but CI on a hosted runner isn't verified until this step.

## Step 6. Afterwards

- Recommended: protect `main` against force-push and deletion (Settings → Branches).
- Deploy with `docs/DEPLOY_RUNBOOK.md` and run the public smoke (`DEPLOYMENT_PROFILES.md`, `PUBLIC_SMOKE.md`).
- Update the README live-URL line only after the public smoke passes (owner checklist item 10).
