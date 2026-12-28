# Set up the gate in a repository

The gate rates each pull request in GitHub Actions and posts the verdict as a check. It needs three files on the default branch and a GitHub App that posts the check. In `shadow` mode, the default, the check is always neutral and blocks nothing.

## 1. Install the token broker's App

Install [octo-sts](https://github.com/apps/octo-sts/installations/new) on the repository. It gives the gate a token for a few minutes, only when the run matches the trust policy below. An organization with compliance needs can host its own broker instead ([ADR 0017](https://github.com/zendern/priskinator/blob/main/docs/adr/0017-actions-gate-with-oidc-token-broker.md)).

The check posts under the App's name. Don't add another trust policy that grants `checks: write` or `statuses: write`, because whoever matches it could post a fake check.

## 2. Add the files

Copy these from [`templates/github`](https://github.com/zendern/priskinator/tree/main/templates/github):

| File | Goes to |
|---|---|
| `priskinator-signal.yml` | `.github/workflows/` |
| `priskinator-gate.yml` | `.github/workflows/` |
| `priskinator.sts.yaml` | `.github/chainguard/` |

Then change:

- **The default branch**, if it isn't `main`: `branches` in `priskinator-gate.yml` and `ref` in `priskinator.sts.yaml`.
- **`repository_owner` and `subject_pattern`** in `priskinator.sts.yaml`. This prints both values:

  ```sh
  gh api repos/OWNER/REPO --jq '"repository_owner: \(.owner.login)", "subject_pattern: '"'"'repo:\(.owner.login)@\(.owner.id)/\(.name)@\(.id):.*'"'"'"'
  ```

  A repository created before July 15, 2026, and not renamed or transferred since, uses `repo:OWNER/REPO:.*` unless it opted in to [immutable subject claims](https://docs.github.com/en/actions/reference/security/oidc#immutable-subject-claims).
- **Team reviews**, in an organization: uncomment `members: read` in `priskinator.sts.yaml`, and give each team that the policy routes to write access to the repository. Without both, GitHub refuses the review request and the gate only logs a warning. Without `members: read`, an approval can't count for a team either. `shadow` mode asks no one.

Merge them in one pull request. Nothing runs before they are on the default branch, and octo-sts can take 5 minutes to notice a changed trust policy.

## 3. Try it

Open or update a pull request. `priskinator-signal` runs first, then `priskinator-gate`, and a neutral `priskinator` check appears on the commit.

| Event | What the gate does |
|---|---|
| A pull request is opened, pushed to, marked ready or retargeted, or a review is submitted or dismissed | Rates that pull request |
| Someone with write access comments `/priskinator rerun` or `/priskinator evaluate` | Rates that pull request again |
| A push to the default branch | Rates every open pull request, because the policy may have changed |

If no check appears, open the `priskinator-gate` run. A refused token means that the trust policy doesn't match the run.

## Upgrade

`uses:` in `priskinator-gate.yml` and `job_workflow_ref` in `priskinator.sts.yaml` name the same commit. Change both in one pull request. For about 5 minutes after the merge the gate can be refused a token; comment `/priskinator rerun` afterwards.

## What a linter may say

zizmor and arbitre call `workflow_run` and `issue_comment` dangerous, because both run with the default branch's rights. The gate uses them safely: it takes only a commit ID or a pull request number from the event, runs nothing from the pull request, and checks that a commenter has write access ([ADR 0029](https://github.com/zendern/priskinator/blob/main/docs/adr/0029-start-the-gate-from-workflow-run.md)).
