---
status: accepted
date: 2026-12-25
decision-makers: Nathan Zender
---

# Guard what a repository leaves out of scoring

Amends ADR 0007 (Size: which files are left out, and that triggers and floors still see them) and ADR 0019 (`scoring.exclude_paths` is judged one pattern at a time, not as one field).

## Context and Problem Statement

A repo policy's `scoring.exclude_paths` and a base-branch `.gitattributes` `linguist-generated` or `linguist-vendored` mark leave files out of the score. That is how generated assets, such as this repository's 120 verdict cards, stay out of size and spread. Nothing bounded either one, so a repo could exclude `**`, or mark `* linguist-generated`, and switch scoring off. How far may a repository go in leaving its own files out of the score?

## Decision Drivers

- Generated files should not inflate a change's score, and marking them in `.gitattributes` should be enough.
- A repository must not be able to switch scoring off, and an org baseline must be able to decide how much a repo may leave out.
- One bad pattern should not throw away the rest of the policy (ADR 0019).
- A pull request that adds an exclusion must be visible on that pull request (ADR 0010).

## Considered Options

1. Judge each pattern's breadth against the change.
2. Judge each pattern against the files tracked at the base commit, with org-owned limits.
3. Drop repo excludes and keep only `.gitattributes` marks.

## Decision Outcome

Chosen option 2, because a change that only touches assets is entirely assets, so breadth measured against the change would refuse every legitimate exclusion and allow none of the dangerous ones. The base commit's tracked files show how much of the repository a pattern hides.

- **Scoring only.** Exclusions leave files out of size, files, diffusion and test signal. Triggers and floors still see them.
- **No catch-alls.** A repo pattern, or a linguist mark, with no literal path segment and no literal file extension (`**`, `*`, `**/*`, `**/*.*`) is refused. A brace list of literals, as in `**/*.{png,svg}`, counts as literal.
- **A share of the repository.** Linguist marks, then the repo's `exclude_paths`, are admitted in order while together they cover at most `scoring.exclude_limits.max_tracked_share` percent of the files tracked at the base commit. The default is 50%. Exclusions the org baseline or the defaults set are trusted: they are neither judged nor counted.
- **Org limits.** `scoring.exclude_limits.max_repo_patterns` caps how many patterns a repo may add, and 0 forbids repo exclusions. A repo policy may lower either limit. Raising one is refused even over the defaults, unlike other default settings (ADR 0020), because the limits are what stop a repo from switching scoring off.
- **Refusal per pattern.** Each refused pattern or mark is dropped and reported under `policy-weakening-attempt` with the reason; the rest of the policy still applies. Each pattern a repo adds is its own loosening, so a pull request that adds or widens one fires `policy-loosening`, and one that removes a pattern does not.
- **The head is judged like the base.** A head policy is held to the same limits against the base commit's tracked files, so a refusal the base already reports is not a new loosening.

### Consequences

- Good, because generated assets need only a `.gitattributes` line, and no repo can hide more than half of itself from scoring.
- Good, because an org can tighten the share, cap patterns or forbid repo exclusions without a code change.
- Bad, because every evaluation lists the tracked files at the base commit, which grows with the repository.
- Bad, because a share of tracked files counts files, not lines: a few large source files can be outnumbered by many small generated ones. The 50% default leaves room for this repository's cards (about 30% of its files) while refusing anything that hides most of a repository.

### Confirmation

`internal/policy` tests cover each catch-all form, the cap, the org ban, a repo's own lower cap and a refused raise. `internal/scoring` tests cover the share for patterns and marks, alone and together, and a catch-all mark. `internal/engine` tests replay generated cards marked in `.gitattributes` and check they leave size and spread, that a share past the limit is refused, and that adding an exclusion fires `policy-loosening`.

## Pros and Cons of the Options

### Judge breadth against the change

- Good, because it needs no extra read.
- Bad, because a change that only adds assets matches 100% of its own files, so a fair limit refuses it, while a sweeping pattern on a small change passes.

### Judge against the base commit's tracked files, with org-owned limits

- Good, because breadth measures what the pattern hides in the repository, which is what matters.
- Bad, because it reads the full file list on every evaluation.

### Drop repo excludes for `.gitattributes` marks only

- Good, because there is one mechanism.
- Bad, because the same catch-all problem moves into `.gitattributes`, and repos lose a way to exclude files without marking them generated.
