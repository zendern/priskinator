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
| `advisory` | shows the result, never blocks | yes |
| `enforcing` | stays pending while a human review is required | yes |

Don't make an `enforcing` check required yet: every verdict asks for a human review today, so it never passes.

## Evidence

With `--evidence-bucket`, `--evidence-region` and `--evidence-role`, the gate stores a record of each verdict in an S3 bucket before it posts the check. If it can't, the check fails. In `shadow` mode the check stays neutral but says so.

| Flag | What it sets |
|---|---|
| `--evidence-bucket` | The bucket. It needs object lock |
| `--evidence-region` | The bucket's region |
| `--evidence-role` | The role that may write to it, with the policies in `templates/aws` in the repository |
| `--evidence-retention-days` | How long nobody can delete a record. The default is 397 days, which covers 13 months |
| `--evidence-endpoint`, `--evidence-sts-endpoint`, `--evidence-audience` | For an S3-compatible store other than AWS |

The workflow has no settings for these yet.

## Permissions

Posting needs a token that only the workflow can get, so `--mode` works only there.
