# gate

Rates pull requests from CI and can post the verdict on GitHub. You rarely run it yourself: [Set up the gate](../setup.md) gives you a workflow that does.

To see what the gate would say about a pull request, without posting anything:

```sh
export GH_TOKEN=$(gh auth token)
priskinator gate --repository OWNER/REPO --pr 123 --fetch
```

It only rates pull requests that lead to the default branch, on their own or through a stack.

## Modes

In the workflow, `mode` decides what is posted:

| Mode | Check | Label, reviewers and comment |
|---|---|---|
| `print` | none | no |
| `shadow` (the workflow's default) | always neutral | no |
| `advisory` | passes once the review the verdict asks for is done, neutral until then | yes |
| `enforcing` | the same, but pending until then | yes |

## Approvals

| Verdict | Needs approval from |
|---|---|
| low | 1 person |
| medium | 1 person, and a code owner of each owned file |
| high | 2 people, and a code owner of each owned file |
| names reviewer teams | also a member of each team |

One approval can meet several of these. It counts when it is for the latest commit and comes from someone who can write to the repository, not from the author or a bot. Code owners come from the default branch's `CODEOWNERS`. The check lists what is still missing.

Before you require an `enforcing` check, know who can approve: with a single maintainer, or with teams in the policy but no organization, some pull requests can never pass. ADR 0044 has the details.

Posting needs a token that only the workflow can get, so `--mode` works only there.
