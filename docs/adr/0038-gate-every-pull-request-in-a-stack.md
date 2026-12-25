---
status: proposed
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
- A check sits on the commit, so it must stay true if the pull request leaves its stack or is retargeted (ADR 0029).
- No extra setup for an adopter.

## Considered Options

1. Keep gating only pull requests whose own base is the default branch
2. Gate the whole stack, and rate each pull request on everything from the default branch up to it
3. Gate the whole stack, and rate each pull request on its own changes only
4. Option 3, and a pull request's check passes only when everything below it passes too

## Decision Outcome

Chosen option: "Option 3, and a pull request's check passes only when everything below it passes too", because each pull request is rated on what its reviewer sees, and a pass still covers everything that merging the commit brings in.

This replaces the first sentence of the amended rule: **the gate posts its check only for PRs that target the default branch.** A stacked PR targets the base of its stack, which GitHub reports on the PR. Any other PR targets its own base. The rest of that rule stands.

- **Rating.** The risk, score, label, comment and reviewers of a stacked PR come from its own changes: from its merge base with the head of the PR below it. The policy still comes from the default branch.
- **Passing.** Before a stacked PR's check passes, the gate also rates each part of the commit's history below it. When one of those would not pass, neither does this check. GitHub already refuses to merge a stacked PR before the ones below it pass, so this changes nothing inside a stack.
- **One commit, several PRs.** When the same commit is the head of PRs that would be measured differently, it is measured from the default branch.
- A push to the default branch re-evaluates every PR that targets it, stacked ones included.

### Consequences

- Good, because a whole stack can merge at once.
- Good, because a small PR keeps a small score wherever it sits in a stack.
- Good, because retargeting a PR to the default branch without rebasing it can't carry unrated changes in under an old pass. A retarget keeps the commit, so the old check stays until the next run finishes.
- Bad, because a passing check on a tall stack takes one evaluation for each PR below it.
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

### Rate only its own changes, with no condition

- Good, because it is the simplest way to rate each PR alone.
- Bad, because a harmless PR on top of a risky one keeps its pass when it is taken out of the stack and retargeted, and could then bring the risky change in.

## More Information

- [Stacked pull requests: required checks](https://docs.github.com/en/pull-requests/reference/stacked-pull-requests)
