# FINAL-09 sanitization options (decide before anything is applied)

**Status: options only. Nothing has been applied to the repository.** Measured on `release/publication-final` @ `cd033df`: 157 commits, 4 annotated tags, the publication scope. The original repository, all 42 local branches, every worktree, every tag and every evidence file stay exactly as they are under every option. Applying any option needs your explicit choice.

This refreshes `artifacts/release/PUB/sanitization-proposal.md`, which measured the older `release/publication` scope (109 commits).

## 1. Private local paths

**Finding.** There are 242 occurrences of a Windows home-directory path in 27 tracked evidence files. Each one contains your Windows user name and the workspace layout, and none contains a secret. They are:
- F1/F2 Playwright JSON and logs;
- R1 gate files 07, 12, 18 and 19;
- three F3 regression and security files;
- one line in Codex's `artifacts/codex/batch-11/FOODMATCH_SPEC.md`.

The final candidate's own evidence was already redacted before commit. In the history, 28 blob paths carry such paths, because older versions of some files had them too.

| Option | What happens | Rewrites history | Evidence meaning kept | Recommendation |
|---|---|---|---|---|
| **P0. Leave as is** | nothing | no | yes | acceptable if you don't mind the user name being public; your full name is already the author name |
| **P1. Forward redaction** | one new commit replaces each home-directory prefix with `<home>` in the 27 files. Older versions in the history keep the paths | no | yes: only the prefix changes | **recommended** if you want the user name out of the current tree |
| P2. Redact history too | P1 plus a rewrite of every historical blob | yes, every SHA | yes | not recommended: it rewrites the evidence history to hide a user name |

**P1 dry run on an export of `cd033df`** (rehearsal file `rehearsal/p1-dry-run.txt`):
- The tool would change 244 occurrences in 28 files.
- The 28th file is `artifacts/release/final-candidate/tools/pubscan_final.py`. Its two matches are the scanner's own detection patterns, not paths, and redacting them would break the scanner.
- **P1 therefore runs with that file excluded**: 242 occurrences in 27 files, the same set as the PUB rehearsal (`artifacts/release/PUB/gate/08`). That rehearsal showed every changed JSON file still parses and line endings are kept.
- Approving P1 includes the one line in Codex's `FOODMATCH_SPEC.md`. The alternative is to exclude that file as well.

## 2. Author and tagger email

**Finding.** Your institutional address appears:
- as author and committer on all 157 commits;
- as tagger in the four annotated tags (`p3-local-baseline`, `v1.0.0-rc1`, `v1.0.0-rc2`, `v1.1.0-rc1`).

No file contains it. The author name "Abhishek Kumar" stays under every option.

| Option | What happens | Original repository | SHAs | Recommendation |
|---|---|---|---|---|
| **E1. Keep** | publish the history as it is; use your GitHub noreply address for future commits | untouched | unchanged; every SHA quoted in docs and evidence stays valid | recommended **if** you accept the institutional address being public |
| **E2. Rewrite in a separate publication clone** | in a fresh clone only: replace the address in author, committer and tagger fields with your GitHub noreply address, then push that clone to the new empty repository | untouched | every commit SHA changes; trees, dates, messages and content do not | recommended **if** the address must not be public |
| E3. Squashed snapshot | one fresh commit of the final tree | untouched | all public history lost | not recommended: loses the dated, incremental development record |

**GitHub note.** If your account has "Keep my email addresses private" and "Block command line pushes that expose my email" switched on, GitHub rejects an E1 push. E2 avoids that.

**E2 rehearsal on this scope** (scratch clone, placeholder noreply address, nothing pushed; `rehearsal/e2-rehearsal.txt`):
- 157 commits before and after.
- Tree SHA, author date, committer date and subject are identical for every commit.
- All four tags were recreated with the new tagger.
- `git cat-file --batch-all-objects` after `gc` finds **0** objects containing the old address.

The rehearsal found one gap and the procedure fixes it: recreated tags must keep their original tagger date (`GIT_COMMITTER_DATE` from the old tag). Without that, the tags would carry the date of the rewrite.

**E2's cost.** SHAs quoted in the docs and evidence (for example `8034112`, `e99dbdf`, `0f4f342`) won't exist in the public copy. The procedure therefore adds a generated `docs/HISTORY_MAP.md` (old → new, one line per commit) as a final commit in the publication clone.

## 3. What I need from you

1. **P0, P1 or P2.** P1 can also be "P1 except Codex's file".
2. **E1, E2 or E3.** For E2, give the exact noreply address (`<id>+kumarabhik@users.noreply.github.com`; GitHub shows it under Settings → Emails).
3. **Which tags travel:**
   - (a) `v1.1.0-rc1` plus a final `v1.1.0` on the publication commit; or
   - (b) also `v1.0.0-rc1` and `v1.0.0-rc2`.

   `p3-local-baseline` stays local unless you say so.
