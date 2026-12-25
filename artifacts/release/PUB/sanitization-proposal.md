# Publication sanitization proposal (PUB-01 to PUB-03)

**Status: proposal only.** Nothing in this document has been applied to the repository. The original repository, every agent branch, every worktree and both release tags stay as they are under every option below. Publishing needs the owner's explicit approval (`OWNER_CHECKLIST.md`).

Proposed public repository name: **`tomato-live`**.

Proposed publication scope: the branch `release/publication` (`b95b50b`: `integration/p1` at `v1.0.0-rc2` plus one evidence-index commit), pushed as `main`, with the tags `v1.0.0-rc1` and `v1.0.0-rc2`. No other branch is pushed. Two local branches each hold one commit that is not in this scope (`codex/batch-06`, `infra/codex-simulator`); they stay local.

## 1. Findings (scan of every blob and commit message reachable from `release/publication`)

Evidence: `gate/06-publication-scope-scan.txt` (109 commits, 2,069 blobs), with R2 `gate/28` for the working tree.

### 1.1 Secrets: none found

- **Exact values:** 25 secret values taken from the 10 local secret files that belong to this project (the main and Codex `deploy/.env`, both e2e `stack.env` files, the R1 and R2 rehearsal env files, the R2 admin password). None appears in any blob or any commit message.
- **Shapes:** 0 hits for Anthropic, OpenAI-style, AWS, GitHub, Slack, Google and Stripe live keys, and for private keys.
- **The only pattern hits** are the ones already classified in F3, R1 and R2:
  - synthetic scanner fixtures in `frontend/src/test/secretGuard.test.js`, plus one F3 evidence file quoting them;
  - 11 credentialed-URL paths that are placeholders (`<pw>`, `***`, `<generated>`, `<secret>`), a one-letter unit fixture, or the CI service password `ci-only-password`, which exists only inside the CI job's throwaway database.
- **Not read:** `.env` files of unrelated projects elsewhere on this machine. The shape patterns would have caught any such key pasted into this repository.
- **Not reviewed by OCR:** the 186 PNG, 14 JPG and 10 WebP images. They are screenshots of the app with seeded demo data, and Unsplash food photos.

### 1.2 Personal email addresses

| Where | What | Count |
|---|---|---|
| Commit author and committer | the owner's institutional address (not repeated here, so this file does not reveal it) | all 109 commits (218 fields) |
| Annotated tag objects (tagger) | the same address | `v1.0.0-rc1`, `v1.0.0-rc2`, and `p3-local-baseline` (reachable, so it travels with a `--tags` push) |
| File contents | none | — |

Every other address is expected and not personal to the owner:
- `noreply@anthropic.com` in 93 `Co-Authored-By` trailers;
- Damian Gryski's address in a third-party licence file, where it must stay;
- a `git@github.com:` placeholder;
- two random byte matches inside compressed PNG data.

The author name "Abhishek Kumar" appears in every commit.

### 1.3 Local machine paths

- **Working tree:** 242 occurrences in 27 tracked files, all Windows home-directory paths containing the Windows user name.
- **History:** 28 blob paths, because older versions of some evidence files also contain paths.

All of them are evidence files:
- F1/F2 Playwright result JSON and logs (213);
- R1 `gate/07`, `12`, `18` and `19` (23);
- F3 `security/secret-scan-tracked.txt` and `regression/*` (5);
- one line in Codex's `artifacts/codex/batch-11/FOODMATCH_SPEC.md`.

They reveal the Windows user name and the workspace folder layout. They contain no secret. `/home/ops` in `docs/DEPLOYMENT.md` is the documented placeholder user and is kept.

## 2. Options

### 2.1 Local paths

| Option | What | Keeps evidence | Rewrites history | Recommendation |
|---|---|---|---|---|
| **P1. Forward redaction** | One new commit replaces each home-directory prefix with `<home>` in the 27 files (`tools/redact_local_paths.py --apply`). Older versions in history keep the paths | yes: only the prefix changes, and each file gets the same meaning | no | **Recommended** |
| P2. Redact history too | Also rewrite every historical blob | yes | yes, all SHAs | Not recommended: it rewrites evidence history to hide a user name already implied by the author name |
| P0. Leave as is | — | yes | no | Acceptable if the owner does not mind the user name |

P1 rehearsal on an exported copy (`gate/08`):
- 242 occurrences in 27 files redacted, and 0 left.
- In `diff -r`, every added line contains `<home>`, so nothing else changed.
- All 12 changed JSON files still parse, and no JSON file regressed.
- Line endings are preserved, because the tool reads and writes bytes.

Codex owns `artifacts/codex/*`. P1 changes one line in Codex's `FOODMATCH_SPEC.md`, so the owner's approval of P1 includes that line; the alternative is to leave that one file unredacted.

### 2.2 Email address

| Option | What | Original repo | SHAs | Recommendation |
|---|---|---|---|---|
| **E1. Keep** | Publish the history as it is. Use a GitHub noreply address for future commits only | untouched | unchanged; every SHA quoted in docs and evidence stays valid | Recommended **if** the owner accepts the institutional address being public |
| **E2. Rewritten publication copy** | In a **separate** clone: replace the address in author, committer and tagger fields with the owner's GitHub noreply address, push that copy to the new empty repository | untouched (the rewrite happens only in the new clone) | every commit SHA changes; trees, dates, messages and content do not | Recommended **if** the address must not be public |
| E3. Squashed snapshot | One fresh commit of the final tree | untouched | all history lost publicly | Not recommended: loses the incremental, dated development record |

E2 rehearsal in a scratch clone (`gate/09`):
- 109 commits before and after.
- Tree SHA, author date, committer date and subject are byte-identical for every commit.
- 218 identity fields now carry the noreply address.

The rehearsal found two traps, and the procedure below handles both:
1. `git filter-branch --tag-name-filter cat` moves the tags but **keeps the old tagger email** inside the annotated tag objects. The tags must be recreated.
2. filter-branch leaves backup refs (`refs/original/*`), and the clone keeps a remote-tracking ref to the old commits. Both must be deleted, and only `main` plus tags pushed.

After both steps, no object in the clone contains the old address (`git cat-file --batch-all-objects` after `gc`).

E2's cost: SHAs quoted in docs and evidence (`6697d7f`, `0f4f342`, `9b42c05`, …) do not exist in the public copy. The procedure therefore adds a generated `docs/HISTORY_MAP.md` (old → new, one line per commit) as a final forward commit in the copy.

GitHub note: if the owner's account has "Keep my email addresses private" and "Block command line pushes that expose my email" turned on, GitHub rejects an E1 push. E2 avoids that.

## 3. Procedure after approval (nothing below has been run against the real repository)

**Step 1, P1 (in this repository, a forward commit on `release/publication`):**

```sh
python -I artifacts/release/PUB/tools/redact_local_paths.py . --apply
git add -A && git commit -m "PUB: redact local machine paths in evidence (forward only)"
```

**Step 2a, E1:** push from a fresh clone, so no other local ref can leak:

```sh
git clone --no-local --single-branch --branch release/publication <this repo> tomato-live-pub && cd tomato-live-pub
git branch -m release/publication main
git remote set-url origin https://github.com/<owner>/tomato-live.git     # the new, empty repository
git push origin main && git push origin v1.0.0-rc1 v1.0.0-rc2
```

**Step 2b, E2** (instead of 2a; again only in a new clone):

```sh
git clone --no-local --single-branch --branch release/publication <this repo> tomato-live-pub && cd tomato-live-pub
git log --format=%H > ../old-shas.txt
NEW='<github id>+<github user>@users.noreply.github.com'; OLD='<current author email>'
FILTER_BRANCH_SQUELCH_WARNING=1 git filter-branch --env-filter "
  [ \"\$GIT_AUTHOR_EMAIL\" = '$OLD' ] && GIT_AUTHOR_EMAIL='$NEW'
  [ \"\$GIT_COMMITTER_EMAIL\" = '$OLD' ] && GIT_COMMITTER_EMAIL='$NEW'
  true" --tag-name-filter cat -- --all
for t in v1.0.0-rc1 v1.0.0-rc2 p3-local-baseline; do                      # recreate tags with the new tagger
  c=$(git rev-parse "$t^{commit}"); git cat-file -p "$t" | sed '1,/^$/d' > /tmp/msg
  GIT_COMMITTER_EMAIL="$NEW" git tag -f -a "$t" -F /tmp/msg "$c"; done
git for-each-ref --format='%(refname)' refs/original refs/remotes | xargs -n1 git update-ref -d
git branch -m release/publication main
paste -d' ' ../old-shas.txt <(git log --format=%H main) > /tmp/map      # old -> new
{ echo "# History map"; echo; echo "The public history was rewritten only to replace the author email (trees, dates and messages unchanged). Old SHAs quoted in docs and evidence map to these commits:"; echo; echo '| old | new |'; echo '|---|---|'; awk '{print "| " substr($1,1,7) " | " substr($2,1,7) " |"}' /tmp/map; } > docs/HISTORY_MAP.md
git add docs/HISTORY_MAP.md && GIT_AUTHOR_EMAIL="$NEW" GIT_COMMITTER_EMAIL="$NEW" git commit -m "Add history map (old -> new commit SHAs)"
git reflog expire --expire=now --all && git gc --prune=now
git cat-file --batch-all-objects --batch | grep -ac "$OLD"                 # must print 0
git remote add origin https://github.com/<owner>/tomato-live.git
git push origin main && git push origin v1.0.0-rc1 v1.0.0-rc2
```

Pushing `p3-local-baseline` is optional. It is an older local baseline tag; the proposal pushes only the two release tags.

**Afterwards, in either case:**
- set `git config user.email <noreply address>` in the publication clone for future commits;
- do not push other branches;
- never force-push (the target repository is new and empty).
