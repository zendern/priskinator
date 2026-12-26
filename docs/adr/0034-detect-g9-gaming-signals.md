---
status: accepted
date: 2026-12-24
decision-makers: Nathan Zender
---

# Detect G9 gaming signals with ast-grep rules and two change-shape checks

Amends ADR 0006 (Decision Outcome: G9).

## Context and Problem Statement

ADR 0006 lists the G9 gaming signals and says they are found in added lines with tree-sitter, so a match inside a string never fires. ADR 0026 gave priskinator a pinned ast-grep to run such rules, but no rules shipped, so every verdict listed G9 as not checked. Suppressions, skips and CI flags are syntax; deleted tests and snapshot-only changes are not, since they are about what a change removes or leaves out. How is each G9 rule detected, and for which languages first?

## Decision Drivers

- Text inside a string, a plain comment or an unrelated key must not fire (#25).
- Only added lines count (ADR 0006), and a missing or wrong ast-grep fails closed (ADR 0026).
- Cover the languages of the first adopters before the long tail.

## Considered Options

1. Every G9 rule as an ast-grep rule
2. Syntax rules in ast-grep; test deletion and snapshot-only checked from the change itself
3. Regular expressions over added lines

## Decision Outcome

Chosen option: "Syntax rules in ast-grep; test deletion and snapshot-only checked from the change itself", because those two depend on removed lines and on the files a change does not touch, which ast-grep never sees.

- **Shipped rule pack** (`internal/content/rules/g9.yml`), for Go, Python, JavaScript, TypeScript and TSX:
  - `G9.suppressions` matches comment nodes: `//nolint` and `//lint:ignore`; `# noqa`, `# type: ignore`, `# pylint: disable`, `# pragma: no cover`, `# mypy: ignore`, `# pyright: ignore`; `eslint-disable*`, `@ts-ignore`, `@ts-expect-error`, `@ts-nocheck`, `istanbul ignore`, `c8 ignore` and `v8 ignore`.
  - `G9.test-skips` matches calls and attributes: Go `.Skip`, `.Skipf` and `.SkipNow`; `pytest.mark.skip`, `skipif` and `xfail`, `pytest.skip`, `pytest.xfail`, `unittest.skip*`, `unittest.expectedFailure` and `self.skipTest`; `it`, `describe`, `test`, `context` and `suite` `.skip`, and `xit`, `xdescribe`, `xtest` and `xcontext`.
  - `G9.ci-escape-hatches` matches, in GitHub Actions, GitLab CI and CircleCI files only: `continue-on-error: true` and `allow_failure: true`, `if: false` (both also as `${{ }}`), and `|| true`, `--no-verify`, `exit 0` or `set +e` in the value of a `run`, `script`, `before_script`, `after_script` or `command` key; and `--no-verify` as a word in a shell script. A multi-line `run: |` block is one node, so an added line anywhere in a block that holds a hatch fires.
- **`G9.test-deletion`** (`internal/triggers`) fires for a deleted test file, or a test file whose change removes more assertion lines than it adds. Test files are the class ADR 0028 fixed. An assertion line is counted by pattern (`assert…(`, `expect(`, `t.Error`, `t.Fatal`, `require.…(`, `.should`), not syntax, since removed lines have no tree to parse; this is a net count, so an assertion inside a string adds noise to both sides alike.
- **`G9.snapshot-only`** (`internal/triggers`) fires for each changed snapshot or golden file (`__snapshots__/`, `*.snap`, `*.golden`, `golden/`, `goldens/`, `snapshots/`) when the change touches no source file that isn't a test.
- `G9.test-deletion` and `G9.snapshot-only` run with the path rules, so they are never listed as not checked. The other three are listed when ast-grep can't run, as ADR 0026 says.

### Consequences

- Good, because G9 now runs on every change and a match inside a string or a plain comment never fires.
- Good, because each rule has fixtures with positive and negative cases (`internal/content/testdata/g9`).
- Bad, because Rust, Java, Ruby and the other patterns ADR 0006 lists (`#[allow]`, `@SuppressWarnings`, `rubocop:disable`, `#[ignore]`, `@Disabled`, `@Ignore`) are not covered yet.
- Bad, because golden files kept under `testdata/` with other names (this repo's `.txt` and `.json` goldens) are not seen as snapshots; naming every `testdata/` file a snapshot would fire on fixtures too.
- Neutral, because a rule without paths can't be scoped by policy, only switched off or have its risk changed.

### Confirmation

`internal/content/g9_test.go` scans the fixtures and checks every match and every rule's positive case; `internal/triggers/g9_test.go` covers test deletion and snapshot-only.
