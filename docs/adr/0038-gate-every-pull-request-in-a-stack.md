---
status: accepted
date: 2026-12-24
decision-makers: Nathan Zender
---

# Gate every pull request in a stack, and rate each on its own changes

Amends ADR 0029 (Triggers, "The gate posts its check only for PRs into the default branch").

## Context and Problem Statement

In a GitHub stack, only the bottom pull request has the default branch as its base. Each of the others is opened against the branch below it. ADR 0029 posts the check only for pull requests into the default branch, so it skips them.

GitHub evaluates required checks for every pull request in a stack against the base of the stack, and can merge the whole stack at once. With the gate required, the skipped pull requests would have no check, and the stack could only merge one pull request at a time.

Which pull requests in a stack does the gate check, and what does each check cover?

## Decision Drivers

- A stack can merge in one go when every pull request in it passes.
- Splitting work into small stacked pull requests must not raise their risk.
- No extra setup for an adopter.

## Considered Options

1. Keep gating only pull requests whose own base is the default branch
2. Gate the whole stack, and rate each pull request on everything from the default branch up to it
3. Gate the whole stack, and rate each pull request on its own changes only
4. Option 3, and also hold a pull request's check back until everything below it passes

## Decision Outcome

Chosen option: "Gate the whole stack, and rate each pull request on its own changes only", because each pull request is rated on what its reviewer sees, and GitHub already refuses to merge one before the ones below it pass.

This replaces the first sentence of the amended rule: **the gate posts its check only for PRs that target the default branch.** A stacked PR targets the base of its stack, which GitHub reports on the PR. Any other PR targets its own base. The rest of that rule stands.

- **Rating.** The risk, score, label, comment and reviewers of a stacked PR come from its own changes: from its merge base with the head of the PR below it. The policy still comes from the default branch.
- **Leaving the stack.** Retargeting a PR fires `pull_request` with the `edited` action, which starts a new run (ADR 0029). It is then measured from its new base.
- **One commit, several PRs.** When the same commit is the head of PRs that would be measured differently, it is measured from the default branch.
- A push to the default branch re-evaluates every PR that targets it, stacked ones included.

### Consequences

- Good, because a whole stack can merge at once.
- Good, because a small PR keeps a small score wherever it sits in a stack.
- Bad, because a retarget keeps the commit, so the check from inside the stack stands until the new run replaces it. Any required check has this gap. We accept it and rely on GitHub to enforce the check.
- Bad, because the gate has to list every open PR, since GitHub's filter by base leaves stacked ones out.

### Confirmation

Tests in `internal/forge/github` cover which branch a PR targets. Tests in `internal/gate` evaluate the second PR of a stack.

## Pros and Cons of the Options

### Gate only pull requests whose own base is the default branch

- Good, because it is the simplest rule.
- Bad, because a required check blocks merging a stack at once.

### Rate everything from the default branch

- Good, because a commit has the same verdict inside and outside a stack.
- Bad, because PRs high in a stack rate high on total size alone.

### Hold the check back until everything below passes

- Good, because it closes the retarget gap.
- Bad, because it repeats what GitHub enforces inside a stack, and takes one evaluation for each PR below.

## More Information

- [Stacked pull requests: required checks](https://docs.github.com/en/pull-requests/reference/stacked-pull-requests)
