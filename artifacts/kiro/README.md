# Preserved Kiro QA evidence

Kiro's worktree `../Accio-qa-kiro` is on branch `qa/kiro-independent-verification` at `9e6b851` (P0 batch 1). That branch has **no commits of its own**. Its only unique content was one untracked file, which is copied here byte-for-byte (UTF-16 output; the `-text` attribute keeps git from converting it):

| File | sha256 | Origin |
|---|---|---|
| `run-01/03-unit.txt` | `1272449ee96be8dc085e5da2f7721b0b5ae0be515acffa4276493045c6e5e910` | `../Accio-qa-kiro/artifacts/kiro/run-01/03-unit.txt` (written 2026-12-22 10:19 +0530) |

Content: `go test` unit output against the P0 batch 1 tree, with every package `ok` or `[no test files]`. It is historical evidence only and says nothing about later commits.

The worktree, the branch and the `tomato-qa-kiro-*` containers were left untouched. The containers were still running at preservation time, so closing them needs the owner's go-ahead.
