# evaluate

Rates a change and prints the verdict.

```sh
priskinator evaluate                               # what this branch adds to the default branch
priskinator evaluate --pr 123                      # a GitHub pull request, with a token in GH_TOKEN
priskinator evaluate --base v1.0.0 --head v1.1.0   # between two revisions
```

Only commits count, not uncommitted work. The rules come from the policy on the base, not the one in the change.

| Flag | Meaning |
|---|---|
| `--format` | `human` (default), `json` or `markdown` |
| `--pr` | An open pull request, instead of `--base` and `--head` |
| `--repository` | Where the pull request is, as `owner/name`, if it isn't the clone's origin |
| `--fetch` | Download the pull request's commits instead of using the clone's |
| `--repo` | The clone, if it isn't the current folder |
| `--org-policy` | An [organization baseline](../policy/reference.md#organization-baseline) |
| `--evidence-dir` | An existing folder to store a record of the evaluation in |

## Use the result in a script

A high rating still exits 0, so read the rating from the JSON:

```sh
priskinator evaluate --format json | jq -r .risk
```

```text
high
```

[The JSON output](../verdict.md#the-json-output) describes the rest.
