---
status: proposed
date: 2026-12-26
decision-makers: Nathan Zender
---

# Skip a file too large to scan, name it, and check the rest

Amends ADR 0003 (Failure handling: the row for content rules that could not run) and ADR 0026 (Decision Outcome: Failure).

## Context and Problem Statement

The content checks read files up to 1 MiB, and the secret scan up to 16 MiB (ADR 0026, ADR 0039). Under ADR 0026 one changed file over the limit failed all of them, so a large lockfile hid a secret or a removed auth guard in the file next to it. Scoring 4,050 past pull requests from five open source repositories, 163 had such a file. How should the gate treat a file it can't read without losing what it could have found in the others?

## Decision Drivers

- Fail closed (ADR 0003): a file that wasn't checked must not look like a file that was clean.
- A reviewer should see everything the checks can find, and which file they still have to read.
- A pull request can add a large file on purpose, so doing that must never make a verdict look better.

## Considered Options

1. Fail every content check when one file is too large (ADR 0026)
2. Skip the file, check the rest, and keep the verdict degraded at high risk, naming the file
3. Skip the file, check the rest, and rate the skip lower than high
4. Raise the size limit

## Decision Outcome

Chosen option: "Skip the file, check the rest, and keep the verdict degraded at high risk, naming the file", because it only adds findings. No verdict gets a lower rating than before.

- **What is skipped.** A changed file whose head or base copy is over the limit of the check reading it. Each check skips on its own: a 2 MiB file is skipped by the ast-grep rules and still scanned for secrets.
- **What the verdict says.** `evaluation: degraded`, `content-unavailable` at high risk with one reason per skipped file, naming it, `human_review: required` and `bot_eligible: false`. Findings in the other files fire as usual.
- **Not checked yet.** A check that skipped a file leaves its rules in `not_evaluated`, since it did not cover the whole change.
- **What still fails the whole check.** Any other failure, including a gitleaks settings file or a base copy of a scanned file that is over the secret scan's limit.

### Consequences

- Good, because a secret, a new dependency or a removed guard beside a large file is now found and routed to its reviewers.
- Good, because the verdict names the file a person has to read.
- Bad, because a pull request with a large generated file, such as a lockfile, is still rated high for that alone. Rating it lower is a loosening and needs its own decision.
- Bad, because `not_evaluated` can list a rule that also fired.

### Confirmation

`internal/engine` tests put a large file ahead of one with a finding, for added lines, removed lines, manifests and secrets, with the large copy at the head and at the base, and check that both are reported.

## Pros and Cons of the Options

### Fail every content check when one file is too large

- Good, because it is simple.
- Bad, because one large file hides everything else in the change.

### Skip the file and rate the skip lower than high

- Good, because fewer pull requests with lockfiles are rated high.
- Bad, because adding a large file becomes a way to get code past the checks at a lower rating.

### Raise the size limit

- Good, because fewer files are skipped.
- Bad, because some file is always larger, and ast-grep has to parse it within the time limit.
