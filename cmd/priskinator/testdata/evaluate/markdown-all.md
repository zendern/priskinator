<picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/zendern/priskinator/main/assets/verdict/v1/medium-low-1-dark.svg"><img src="https://raw.githubusercontent.com/zendern/priskinator/main/assets/verdict/v1/medium-low-1-light.svg" alt="medium risk" height="72"></picture>

> [!WARNING]
> Evaluation degraded: AI assessment unavailable

| Human review | required |
|:--|:--|
| **Set by** | a floor (the score alone is low risk) |
| **Score** | 5 (medium from 20, high from 50) |
| **Triggers** | ` G7.security-paths ` (Security \*paths\*) |
| **Reviewers** | ` security ` |

<details>
<summary>Score breakdown</summary>


| Factor | Points | Detail |
|---|--:|---|
| size | +5 | 60 lines |

Floor: auth code raises the risk to medium for ` auth/login.go `

Excluded from scoring: ` go.sum `

Note: a note

<sub>Factors that added no points are hidden. [How priskinator scores a PR](https://github.com/zendern/priskinator/blob/main/docs/verdict.md)</sub>

</details>

<details>
<summary>Reasons (1)</summary>

| Rule | File | Detail |
|---|---|---|
| ` G7.security-paths ` | ` auth/login.go ` | matches "auth/\*\*" |

</details>
