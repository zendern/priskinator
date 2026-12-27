# Write a policy

priskinator works without a policy: its [built-in rules](../verdict.md#triggers) already watch CI, dependencies, security code and more. A policy adds what only your repository knows.

## 1. Create the file

Put it at `.priskinator/policy.yaml`. This one is for a shop:

```yaml
{{#include ../examples/shop/.priskinator/policy.yaml}}
```

It uses the three things most policies need:

| To | Use |
|---|---|
| Send changes to a path to a team | A new rule, named `repo.` and then lowercase words joined by hyphens |
| Watch more paths with a built-in rule | `add_paths` on that rule |
| Set a minimum rating for a path | `scoring.floors` |

A rule names its reviewers. A floor only raises the rating.

Paths are globs from the root of the repository. `**` matches any number of folders, and case doesn't matter.

## 2. Test it

Write [a few tests](test.md) next to it, then run:

```sh
priskinator test-policy
```

## 3. Merge it

A pull request is rated by the policy on the branch it targets, so a new policy counts only once it is merged. That also means a pull request can't loosen the rules it is rated by.

A change to the policy is always rated high. If it weakens a built-in rule, the verdict lists each weakening:

```text
reasons:
  G2.gate-governance: .priskinator/policy.yaml: matches ".priskinator/**"
  policy-loosening: /scoring/thresholds/medium: raises 20 to 30
```

It doesn't list a rule of your own that you weaken. [Tests](test.md) catch that.

## Common changes

**Name your own teams.** The built-in rules ask for `platform` and `security`. Replacing one counts as a weakening, so a reviewer sees it once.

```yaml
version: 1
triggers:
  G1.ci-workflows:
    reviewers: [devops]
```

**Leave generated files out of the score.** Rules still see them.

```yaml
version: 1
scoring:
  exclude_paths: ["assets/generated/**"]
```

**Turn a built-in rule off.**

```yaml
version: 1
triggers:
  G9.snapshot-only:
    enabled: false
```

**Check the file as you type.** Editors that use the YAML language server read this first line:

```yaml
# yaml-language-server: $schema=https://raw.githubusercontent.com/zendern/priskinator/main/internal/policy/policy.v1.schema.json
version: 1
```

The [reference](reference.md) lists every setting.
