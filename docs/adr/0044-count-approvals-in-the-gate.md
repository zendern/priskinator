---
status: proposed
date: 2026-12-28
decision-makers: Nathan Zender
---

# Count approvals against the verdict in the gate

Implements ADR 0004 (option A) and the approval rules of ADR 0009 (decision 3).

## Context and Problem Statement

ADR 0004 says which approvals a verdict needs, and that the gate's check carries them because GitHub's own settings can't vary with risk. Its table leaves open what "a code owner for the touched paths" means, whether one person can meet several requirements, and what happens when a team can't be read. How does the gate count approvals?

## Decision Drivers

- Anything unknown keeps the check waiting, never passes it.
- The pull request can't choose its own approvers.
- No more people than the risk calls for.

## Considered Options

1. Count in the gate, with code owners read from the base branch's CODEOWNERS
2. Count in the gate, and leave code owners to GitHub's own setting
3. Leave all of it to GitHub's settings

## Decision Outcome

Chosen option: "Count in the gate, with code owners read from the base branch's CODEOWNERS", because GitHub can't ask for a code owner only from medium risk up.

**What a verdict needs**

| Verdict | Approvals |
|---|---|
| low | 1 |
| medium | 1, and an owner of each owned file |
| high | 2, and an owner of each owned file |
| names reviewer teams | also one member of each team |

- The requirements overlap. One approval can count toward the total, as a code owner and for a team.
- A file with several owners needs any one of them, as on GitHub. A file nobody owns, or a repository without CODEOWNERS, adds nothing beyond the total.
- A failed evaluation fails the check whatever the approvals.
- The numbers are fixed. A policy setting can come when someone needs one.

**Which approvals count**

- The reviewer's latest decision on the pull request is an approval of the current head commit. A later request for changes or a dismissal cancels it. A later comment doesn't.
- The reviewer can write to the repository, is not the author, and is not a bot.
- Team membership is read when the gate counts, which is right after each review, and again on every later run.

**Code owners** come from the default branch's CODEOWNERS, parsed as GitHub does. A renamed file needs an owner of the old path too. An owner written as an email address can't be matched to an account, so it never counts.

**One maintainer.** GitHub doesn't let authors approve their own pull requests, so a repository with one person, working with AI, needs another way. Its policy can let the author confirm instead:

| Verdict | Instead of the approvals above |
|---|---|
| low | the author's confirmation |
| medium, high | the author's confirmation, and an AI review that passes |

- The setting is off by default, and turning it on is a policy loosening. An organization's policy can rule it out.
- The author confirms with the comment `/priskinator approve <commit>`. It counts only for the current head, and only from an author who can write to the repository. The check gives the exact line to paste.
- An AI review passes when it finished for the same head and didn't raise the risk. One that failed, or didn't run, leaves the check waiting.
- The confirmation stands in for the total and the code owners, not for a team that the verdict names.
- The check calls it a self-approval, never a review.
- It is built after the AI review ([#290](https://github.com/zendern/priskinator/issues/290)). Until then, such a repository stays in advisory mode.

**When something can't be read**, such as a team without `members: read`, that requirement stays open and the check says why.

**Modes.** Every mode shows the count in the check. Enforcing waits until every requirement is met, advisory passes then and is neutral before, and shadow is always neutral.

When one commit is the head of several pull requests, each must meet the requirements, because they share the check.

### Consequences

- Good, because the check passes exactly when the review the risk calls for has happened.
- Good, because a review already starts the gate (ADR 0029), so the count needs no new trigger.
- Bad, because an AI that uses the maintainer's own account can post the confirmation too. The AI review is the second check on that.
- Bad, because reviewer teams need an organization and `members: read`. Elsewhere, a policy that names teams never passes in enforcing mode.
- Bad, because someone who pushed to another person's pull request can approve it. GitHub's "approval of the most recent reviewable push" setting covers that (ADR 0009).

### Confirmation

Tests assert the requirements for each verdict, and that stale, dismissed and bot approvals, and approvals by the author, people without write access and people outside a required team don't count.

## Pros and Cons of the Options

### Leave code owners to GitHub's own setting

- Good, because there is no file to parse.
- Bad, because the setting applies to every pull request, low risk included, or to none.

### Leave all of it to GitHub's settings

- Good, because there is nothing to build.
- Bad, because every pull request needs the same review whatever its risk.

## More Information

- [About code owners](https://docs.github.com/en/repositories/managing-your-repositorys-settings-and-features/customizing-your-repository/about-code-owners)
- Recording the approvals that counted is the merge record's job ([#49](https://github.com/zendern/priskinator/issues/49)).
