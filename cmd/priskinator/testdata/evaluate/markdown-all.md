### 🟡 medium risk · human review required

<picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/zendern/priskinator/main/assets/verdict/v1/medium-dark.svg"><img src="https://raw.githubusercontent.com/zendern/priskinator/main/assets/verdict/v1/medium-light.svg" alt="medium risk" height="64"></picture>

> [!WARNING]
> Evaluation degraded: AI assessment unavailable

| | |
|---|---|
| **Set by** | the score |
| **Score** | 🟩⬜⬜⬜⬜⬜⬜⬜⬜⬜⬜⬜ 5 |
| **Triggers** | ` G7.security-paths ` (Security \*paths\*) |
| **Reviewers** | ` security ` |

<details>
<summary>Score breakdown</summary>

Each square is 5 points. Medium starts at 20 and high at 50.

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
