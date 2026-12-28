# Policy reference

Every setting in `.priskinator/policy.yaml`. Only `version` is required. An unknown key is an error, so a typo can't turn a rule off.

To see the values in force, defaults included, run [`priskinator explain`](../commands/explain.md). The defaults are in [`defaults.yaml`](https://github.com/zendern/priskinator/blob/main/internal/policy/defaults.yaml).

| Setting | Meaning | Default |
|---|---|---|
| `version` | Format of this file. Always `1` | |
| `match.case_sensitive` | Match paths by case | `false` |
| `comment_only.risk` | Rating when a watched file only had comments edited | `low` |

## Rules: `triggers.<name>`

A built-in name, such as `G1.ci-workflows`, changes that rule. A name of your own starts with `repo.`.

| Setting | Meaning |
|---|---|
| `description` | Shown in the verdict |
| `paths` | Globs the rule watches. On a built-in rule, replaces its list |
| `add_paths` | Globs to watch as well as the built-in ones |
| `reviewers` | Teams to ask, such as `payments` or `my-org/payments` |
| `risk` | Rating when the rule fires: `low`, `medium` or `high` |
| `enabled` | `false` turns the rule off |
| `comment_only` | `full` keeps the rule's rating even when only comments changed |

## Waivers: `waivers`

A waiver keeps one rule from firing for some paths until a date. Every setting is required.

| Setting | Meaning |
|---|---|
| `id` | Names the waiver in verdicts, such as a ticket number |
| `rule` | The rule to waive, such as `G6.build-scripts` |
| `paths` | Globs of the files it covers |
| `justification` | Why the exception is fine |
| `owner` | Who answers for it |
| `expires` | Last day it applies (UTC), as `2027-02-28`. At most 90 days ahead |

You can't waive a rule that the organization baseline sets. `test-policy` ignores waivers.

## Score: `scoring`

| Setting | Meaning | Default |
|---|---|---|
| `thresholds` | Points at which the score becomes `medium` and `high`. Set both | 20 and 50 |
| `factors` | [Points for each factor](../verdict.md#score) | |
| `floors` | Minimum ratings, each with `paths` and `risk` | none |
| `floors[].description` | Why the floor exists | |
| `floors[].skip_tests` | `true` leaves test files out of the floor | `false` |
| `exclude_paths` | Files to leave out of the score, added to the built-in list | lockfiles, vendored and generated code |
| `exclude_limits.max_excluded_percent` | Most of the repository's files that can be left out | 50 |
| `exclude_limits.max_repo_patterns` | Most `exclude_paths` a repository can add | no limit |

## Size limits: `limits`

A change over the file or line limit is rated high.

| Setting | Meaning | Default |
|---|---|---|
| `max_changed_files` | Files in one change | 300 |
| `max_changed_lines` | Added plus removed lines | 5000 |
| `max_file_bytes` | A larger file fires `G10.oversize-file` | 1048576 |

## Organization baseline

`--org-policy <file>` adds a policy in the same format between the defaults and the repository's. A repository can tighten what the baseline sets, never loosen it. An attempt is ignored and shown as `policy-weakening-attempt`.

New rules in a baseline start with `org.`. It can also set `scoring.repo_skip_tests: false`, so that no repository uses `skip_tests`.

The gate action can't take a baseline yet, only the commands.

## AI: `ai`

The settings exist, but nothing uses them yet.
