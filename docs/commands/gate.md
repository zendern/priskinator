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

Posting needs a token that only the workflow can get, so `--mode` works only there.
