---
status: accepted
date: 2026-12-24
decision-makers: Nathan Zender
---

# Rate changes that only edit inert comments lower

Amends ADR 0006 (Decision Outcome: matching rules) and ADR 0007 (Decision Outcome: floors and the size and test-signal factors).

## Context and Problem Statement

#156 changed one comment in `internal/policy/defaults.yaml` and was rated high: the repo policy adds that file to `G2.gate-governance` (high), and its floor rates anything under `internal/policy/**` high. The score alone was 5. Comment edits in watched files (license headers, typo fixes, doc comments) are common, and rating them high teaches reviewers to ignore the rating, which ADR 0013 warns about (#157). How can a comment edit be rated for what it is without letting a code change through as one?

## Decision Drivers

- Fail closed (ADR 0003): when priskinator can't show a change is comment-only, it keeps today's behaviour.
- Owners still see changes to what they own: a comment can be wrong or misleading.
- Some comments are code to a tool: compiler directives, suppressions, shebangs, and text a model reads (ADR 0002, T8).
- No regexes over source: a comment marker inside a string is not a comment (ADR 0012).

## Considered Options

1. Keep rating every change to a watched file at the rule's risk
2. Drop comment-only files from triggers and floors altogether
3. Keep the triggers, at a lower risk the policy sets, and skip floors and scoring for comment-only files

## Decision Outcome

Chosen option: "Keep the triggers, at a lower risk the policy sets, and skip floors and scoring for comment-only files", because the owners still see the change and the rating matches its risk.

- **Detection.** The engine marks a file comment-only when it was modified in place (same path, same mode, text, not LFS) and both sides compare equal with comments removed:
  - Go: the `go/scanner` token stream, comments left out. A file with any `"C"` string (a cgo preamble) never counts.
  - YAML: every document decoded as data, anchors and aliases resolved; a parse error or duplicate key never counts.
  - Python, shell, JavaScript, TypeScript and TSX: ast-grep's comment nodes removed, line by line, trailing space trimmed. A line that held only a comment is dropped; a blank line is kept, so adding blank lines is not a comment edit. A side ast-grep parses with an error never counts.
  - Any other language (TOML and JSON included for now), a prompt-like path (any path containing "prompt"), or a file larger than 1 MiB is never comment-only.
- **Comments that are code.** A changed line holding a code marker anywhere keeps the file at full risk: Go directives (`//go:`, `//line`, `// +build` and other `// +` generator tags, `//export`), example `// Output:`, `Code generated`, suppressions and pragmas (`nolint`, `noqa`, `nosec`, `type:`, `pragma`, `pylint:`, `eslint`, `@ts-`, `shellcheck`, `yamllint` and others), shebangs, encoding lines, modelines, parser directives, `$schema` and `yaml-language-server`. The list in `internal/content` errs toward finding a marker.
- **Triggers.** A path rule whose matched files are all comment-only still fires and names its reviewers, at the policy's `comment_only.risk` (default `low`) when that is below its own risk, with "comment-only change" in the reason. A rule that also matched a code change, a G10 shape rule and a content rule keep their risk.
- **Floors and factors.** Floors skip comment-only files. Their lines count toward neither `size` nor `test_signal`; a comment-only test edit is not a test change. They still count as changed files and directories.
- **The AI pass**, when enabled, still sees comment changes.
- **Policy.** `comment_only: {risk: low}` at the top level, and `comment_only: full | reduced` on a rule (`reduced` by default). Layering is tighten-only (ADR 0010): a higher `comment_only.risk` and `full` on a rule are tighter.

Addition to ADR 0006's Decision Outcome: a path rule whose matched files only edit inert comments (ADR 0027) fires at the policy's `comment_only.risk` when that is lower than its own risk, unless the rule sets `comment_only: full`; it still names its reviewers.

Addition to ADR 0007's Decision Outcome: floors skip comment-only files, and their lines count toward neither the size nor the test-signal factor (ADR 0027).

### Consequences

- Good, because comment edits in watched files are rated for what they are, and owners still see them.
- Good, because anything priskinator can't prove stays at today's rating.
- Bad, because detection reads both sides of each candidate file and runs ast-grep once more for Python, shell, JavaScript and TypeScript.
- Bad, because comment lines in a file that also changes code still count at full weight; only whole comment-only files are discounted.

### Confirmation

- `internal/content` tests: per language, a comment-only edit, a directive or pragma edit, a code edit and a mixed edit, plus unknown-language, prompt and unparsable files, and a property test over generated Go files (rewording comments is comment-only; commenting out code never is).
- `internal/verdict`: a fixture replaying #156 (low, G2 still fired), a rule kept at `full`, and a property test that marking files comment-only never raises risk.
- `internal/engine`: the #156 replay against a scratch repo, and mode changes never counting.
- Policy layering cases for both settings.

## Pros and Cons of the Options

### Keep rating every change at the rule's risk

- Good, because it is simple and can't be gamed.
- Bad, because comment edits rated high train reviewers to ignore the rating (ADR 0013).

### Drop comment-only files from triggers and floors

- Good, because the noise goes away entirely.
- Bad, because owners stop seeing edits to what they own, and a misleading comment in a security path can matter.

### Lower risk, triggers kept

- Good, because routing stays and only the rating changes.
- Bad, because it needs a parser per language, so coverage starts with the common ones.

## More Information

- Issues: #157; #156 is the case it replays. #23 (section- and key-aware matchers) is a related way to cut noise in shared files.
