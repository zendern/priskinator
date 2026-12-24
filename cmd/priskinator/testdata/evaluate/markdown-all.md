<picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/zendern/priskinator/main/assets/verdict/v1/medium-low-1-review-dark.svg"><img src="https://raw.githubusercontent.com/zendern/priskinator/main/assets/verdict/v1/medium-low-1-review-light.svg" alt="medium merge risk, human review required" height="104"></picture>

> [!WARNING]
> Evaluation degraded: AI assessment unavailable

**Reviewers:** ` security `

**Policy rules:**
- ` G7.security-paths ` Security \*paths\*

<details>
<summary>Details</summary>

**Score:** 5, which alone is low; raised by a policy rule

<sub>Levels: low 0–19 · medium 20–49 · high 50+</sub>

| Factor | Points | Detail |
|---|--:|---|
| size | +5 | 60 lines |

Policy rule: auth code raises the risk to medium for ` auth/login.go `

a note

<details>
<summary>Excluded from scoring (1)</summary>

- ` go.sum `

</details>

| Rule | File | Detail |
|---|---|---|
| ` G7.security-paths ` | ` auth/login.go ` | matches "auth/\*\*" |

[How priskinator rates a PR](https://github.com/zendern/priskinator/blob/main/docs/verdict.md)

</details>
