<picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/zendern/priskinator/main/assets/verdict/v1/medium-low-1-review-dark.svg"><img src="https://raw.githubusercontent.com/zendern/priskinator/main/assets/verdict/v1/medium-low-1-review-light.svg" alt="medium merge risk, human review required" height="104"></picture>

> [!WARNING]
> Evaluation degraded: AI assessment unavailable

**Reviewers:** ` security ` · **Policy rules:** ` G7.security-paths ` (Security \*paths\*)

<details>
<summary>Details</summary>

**Score:** 5 (medium from 20, high from 50) · score alone: low; raised by a policy rule

| Factor | Points | Detail |
|---|--:|---|
| size | +5 | 60 lines |

Policy rule: auth code raises the risk to medium for ` auth/login.go `

Excluded from scoring: ` go.sum `

Note: a note

| Rule | File | Detail |
|---|---|---|
| ` G7.security-paths ` | ` auth/login.go ` | matches "auth/\*\*" |

<sub>Factors that added no points are hidden. [How priskinator rates a PR](https://github.com/zendern/priskinator/blob/main/docs/verdict.md)</sub>

</details>
