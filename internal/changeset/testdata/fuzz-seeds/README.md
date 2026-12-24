# Fuzz seeds

Readable starting inputs for the fuzz targets in `internal/changeset/fuzz_test.go`. Each file is one input, and its name says what it covers. Every file is also replayed by plain `go test`, so a seed is a regression test too.

The files are byte-exact: the pre-commit whitespace and end-of-file fixers skip this folder, because a diff's blank context line is a lone space and some seeds end without a newline on purpose.

## `raw/*.raw`: `git diff-tree --raw -z` output

Git separates fields with NUL bytes, which editors hide, so here each line is one field and each newline stands for a NUL. A file that ends without a newline ends with an unterminated field.

| Seed | Covers |
|---|---|
| `empty.raw` | No changes |
| `modified-mode.raw` | A modified file that became executable |
| `added-and-deleted.raw` | Two entries: an addition and a deletion |
| `type-change.raw` | A file that became a symlink |
| `rename.raw` | A rename with a similarity score, two paths |
| `copy.raw` | A copy, two paths |
| `submodule.raw` | A submodule pointer change |
| `rename-missing-new-path.raw` | A rename with its second path missing (error) |
| `unknown-status.raw` | A status letter git doesn't use (error) |
| `short-type-change.raw` | Short modes and IDs, last field unterminated; with `line-zero-type-change.diff` it found the line-0 bug |

## `patch/*.diff`: `git diff-tree -p` output

Each file is the patch exactly as git prints it.

| Seed | Covers |
|---|---|
| `empty.diff` | No patch |
| `modify.diff` | Extended headers, context lines and "\ No newline at end of file" |
| `add-zero-context.diff` | An `-U0` addition, old side empty at line 0 |
| `delete-zero-context.diff` | An `-U0` deletion, new side empty |
| `rename.diff` | A rename header naming both paths |
| `quoted-path.diff` | A C-quoted path in the header |
| `type-change.diff` | A type change as git prints it: a deletion block, then a creation block |
| `truncated-hunk.diff` | A hunk with fewer lines than its header says (error) |
| `line-past-side-count.diff` | A removed line in a hunk whose old side has no lines (error) |
| `range-overflow.diff` | A range whose start plus count overflows (error) |
| `line-zero-range.diff` | A one-line range starting at line 0 (error); found the line-0 bug |
| `line-zero-type-change.diff` | The same bug inside a type change (error) |

`FuzzParseRaw` starts from every raw seed, `FuzzSplitBlocks` from every patch seed, and `FuzzAttachPatches` from every pair of the two.

## When the fuzzer finds a crash

`go test -fuzz` writes the failing input to `../fuzz/<FuzzTarget>/<id>` in Go's corpus format and prints a command to rerun it. That folder holds only crashers that are still being fixed.

1. Rerun it with `go test -run=<FuzzTarget>/<id> ./internal/changeset`. The file holds one `[]byte("…")` line per argument, written as a Go string literal.
2. Fix the bug, and add a unit test that names the case.
3. Write each argument out as a seed file here, under a name that says what it covers (for raw input, one field per line), and add a row to the table above.
4. Delete the crasher from `../fuzz/`. The seed now replays it.
