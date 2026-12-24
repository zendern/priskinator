---
status: accepted
date: 2026-12-24
decision-makers: Nathan Zender
---

# `priskinator test-policy` runs a repo's fixtures against its own policy

Amends ADR 0010 (Testing and impact analysis), ADR 0011 (Delivery row, the command's name) and ADR 0022 (Layers, what `internal/engine` and `internal/report` may import).

## Context and Problem Statement

ADR 0010 says `priskinator test` runs the policy fixtures in `.priskinator/tests/`, and that a central policy repository's CI runs them too. It does not say which policy a fixture runs against. Our own fixtures carry their policy inline, because they test the engine. An adopter's fixtures test a policy file, and a command that ignored that file would pass whatever it said. Which policy does each fixture use, and when is there nothing valid to test?

## Decision Drivers

- A fixture must fail when someone breaks the policy file it protects.
- The author runs it before committing, so it reads the working tree.
- A run that tested nothing must not look like a pass (fail closed, ADR 0003).
- One fixture format for our tests and adopters' (ADR 0010).

## Considered Options

1. Every fixture carries its policy inline
2. Fixtures run against the policy file, and a fixture may carry its own instead

## Decision Outcome

Chosen option: "Run against the policy file", because that file is what the fixtures protect.

Addition to ADR 0010, Testing and impact analysis:

- The command is `test-policy`, not `test`. Beside `evaluate`, `test` reads as testing a change. This replaces the name in ADR 0010 and ADR 0011.
- `priskinator test-policy [--repo <path>]` runs every `*.yaml` and `*.yml` file in the repo's `.priskinator/tests/`. `--tests` names another directory.
- Each fixture is evaluated against the defaults, the `--org-policy` file if given, and the repo's working-tree `.priskinator/policy.yaml` if it exists. `--policy` names another file, which must exist.
- A fixture with a `policy` key uses that as its repo policy instead of the file.
- It is an error, exit 1, when there are no fixtures, when one doesn't load, or when the policy file is invalid. An invalid policy inside a fixture is allowed, so a fixture can expect `config-invalid`.
- The command exits 0 when every fixture passes and 1 when any fails.
- Fixtures go through the same `verdict.Evaluate` as a real change. No git or ast-grep runs: a fixture's `content` section gives the content rules' findings as data (ADR 0026), and a file's `comment_only` and `test` keys say what the engine would have found (ADR 0027, ADR 0028).

Replacement for ADR 0022's rows: `internal/engine` may import the core, `internal/fixture` and `internal/fixture/changes`; `internal/report` may import `internal/verdict`, the types it holds, and `internal/fixture`. The engine runs the fixtures and report prints the outcomes. `internal/fixture` stays free of the `testing` package (#147).

### Consequences

- Good, because loosening a policy file breaks the fixtures written for it.
- Good, because a central policy repository can test its baseline with `--org-policy` alone.
- Bad, because the command reads the working tree, so it can disagree with `evaluate`, which reads commits.
- Bad, because without a base commit there are no tracked files to measure, so `scoring.exclude_limits.max_excluded_percent` is not applied: an `exclude_paths` pattern that `evaluate` would refuse as too broad still counts in a fixture. Catch-all patterns and the pattern cap are still refused (ADR 0037).

### Confirmation

`internal/engine` tests cover each policy source and each error, including a fixture that passes until the policy file is loosened. The CLI's goldens cover the output and exit codes.

## Pros and Cons of the Options

### Inline policy only

- Good, because each fixture stands alone.
- Bad, because it never tests the policy file the repo uses.

### The policy file, with an inline override

- Good, because it tests what will run.
- Bad, because a policy change can break many fixtures at once, which is the point but takes work to update.

## More Information

- Issues #32 and #147.
