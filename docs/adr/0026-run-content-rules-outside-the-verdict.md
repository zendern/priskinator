---
status: accepted; amended by 0039, 0040, 0041
date: 2026-12-24
decision-makers: Nathan Zender
---

# Run content rules with a pinned ast-grep, outside the verdict

Amends ADR 0003 (Failure handling: a new row for content rules that could not run) and ADR 0012 (Decision Outcome: how the pinned ast-grep binary is found, checked and run).

## Context and Problem Statement

ADR 0006 defines content rules: G7 security logic, most of G8 and every G9 gaming signal fire on what the added lines say, not on their paths. ADR 0012 chose to run them through a pinned ast-grep binary rather than tree-sitter in process. Until now nothing ran them, and the verdict listed them as not checked yet (#145). Two questions were open (#24, #144): where do the rules run, so `verdict.Evaluate` stays a pure function its tests can call without ast-grep, and how does a security gate run a third-party binary over an untrusted head (ADR 0005) without trusting the repository?

## Decision Drivers

- `internal/verdict` runs no programs; its tests need no ast-grep (#144).
- The PR head is untrusted (ADR 0005): nothing from it is executed or read as configuration.
- Fail closed (ADR 0003): a rule that could not run is not a rule that found nothing.
- Only added lines count (ADR 0006): a match in an unchanged or removed line is not this change's doing.
- One hit type for path and content rules, so reports and evidence treat them alike.

## Considered Options

1. `verdict.Evaluate` calls the content engine itself
2. The engine runs the content rules and passes the findings to the verdict as data, as it does the AI result
3. Each content rule becomes a path rule with a content regex

## Decision Outcome

Amended by ADR 0039: a second scanner, gitleaks, looks for secrets in every changed text file up to 16 MiB, under the same confinement.

Amended by ADR 0040: `content.Version` and its check are gone; `mise.toml` alone pins ast-grep. The original text is kept below for history.

Amended by ADR 0041: a file over the size limit no longer stops the checks on the other files. It is skipped and named, and the verdict still fails closed.

Chosen option: "The engine runs the content rules and passes the findings to the verdict as data", because it keeps the verdict pure and testable, mirrors how the AI result already arrives (ADR 0008), and lets the content engine fail without failing the rest of the verdict.

- **Rule packs.** Rules are ordinary ast-grep rules in YAML, embedded in priskinator (`internal/content/rules/*.yml`) and versioned with it. Each names the policy rule its matches fire in `metadata.trigger`, uses a language priskinator maps to file extensions, and never sets `severity: error`. A pack runs only the rules whose policy rule is enabled; a policy rule counts as checked once a pack covers it, and the verdict stops listing it as not checked yet.
- **The binary.** priskinator runs `ast-grep` from `PATH`, or the path given with `evaluate --ast-grep`. It must report exactly the version in `content.Version`, which `mise.toml` pins and a test keeps equal; any other version fails closed, because a rule can match differently between releases. The CLI release bundles and container image will ship that version (ADR 0011, #141).
- **Running it.** The engine reads each changed text file that some rule's language reads (by extension), from the head commit's objects, up to 1 MiB. The content engine writes those files to a fresh temporary directory with an empty `sgconfig.yml`, and runs `ast-grep scan` there with the rules inline, `--no-ignore` for every ignore source, the file paths listed explicitly, an empty environment, a one-minute timeout and a 16 MiB cap on what it reads back. ast-grep therefore never sees the repository, its configuration or its ignore files, and has nothing to reach the network with.
- **Added lines only.** A match counts when its range covers an added line, and is reported at the first one. A match only in unchanged or removed lines is dropped.
- **As data.** Findings reach `verdict.Evaluate` through `verdict.Input.Content` as `triggers.Finding` values; `triggers.ContentHits` routes them by policy into the same `triggers.Hit` the path rules produce. A finding for a rule the policy doesn't define fires at high risk.
- **Failure.** A missing binary, another version, a non-zero exit, a timeout, output over the cap, output naming a rule or file that wasn't passed, or a file too large or unreadable makes the content result an error. The verdict is then `degraded`, fires `content-unavailable` at high risk with the reason, and keeps listing the content rules as not checked yet. The rest of the verdict is still computed. When no enabled rule reads any changed file, ast-grep isn't run at all, so a change with nothing to scan doesn't need it.

New row for ADR 0003's Failure handling table:

| Condition | Result |
|---|---|
| Content rules could not run (ast-grep missing or another version, timed out, failed, or a file to scan too large or unreadable) | `evaluation: degraded`, `content-unavailable` trigger at high risk, `human_review: required`, `bot_eligible: false`; the content rules stay listed as not checked yet (ADR 0026) |

Addition to ADR 0012's Decision Outcome:

The pinned ast-grep is found on `PATH` or given explicitly, must report exactly the version priskinator's rule packs are written for, and runs over copies of the changed files in a temporary directory with an empty environment, never in the repository (ADR 0026).

### Consequences

- Good, because `internal/verdict` stays a pure function, and a fixture can give content findings as data (`content:` in the fixture format).
- Good, because nothing from the head is executed or read as configuration, and the scanned copies hold only the files the rules read.
- Good, because a broken or missing ast-grep can't make a change look clean: it degrades the verdict to high risk and says why.
- Bad, because every environment that evaluates a change with scannable files needs the pinned ast-grep: CI through mise, and the release bundles and container image once they exist.
- Bad, because a scanned file over 1 MiB degrades the verdict; generated code that large in a scanned language needs a human.

### Confirmation

- `internal/content` tests run the pinned binary with a sample rule: matches on added lines kept, matches on unchanged lines and inside strings dropped, hidden and ignored paths scanned, multi-line matches reported once; and a fake binary for every failure, including another version.
- `internal/verdict` tests and the `content-findings` fixture give findings as data and need no ast-grep.
- `internal/engine` tests cover the wiring: disabled and unknown rules don't run, a missing binary degrades the verdict, a change with nothing to scan needs no binary.
- A test keeps `content.Version` equal to the `mise.toml` pin.

## Pros and Cons of the Options

### `verdict.Evaluate` calls the content engine

- Good, because the verdict has everything in one place.
- Bad, because every verdict test then runs ast-grep, and the verdict stops being a pure function of its input (#144).

### Findings as data, from the engine

- Good, because it matches the AI result and the ADR 0022 layers: the engine gathers inputs, the verdict combines them.
- Bad, because the engine carries one more stage.

### Content regexes on path rules

- Good, because it needs no binary.
- Bad, because a regex can't tell a suppression comment from the same text in a string, which ADR 0012 chose ast-grep to avoid.

## More Information

- Issues: #24 (ast-grep integration), #144 (findings as data), #145 (rules listed as not checked yet). The first rule packs follow in #25 (G9), #26 (G7) and #27 (G8).
