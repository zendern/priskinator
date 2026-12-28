<picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/zendern/priskinator/main/assets/verdict/v2/medium-low-1-review-dark.svg"><img src="https://raw.githubusercontent.com/zendern/priskinator/main/assets/verdict/v2/medium-low-1-review-light.svg" alt="medium merge risk, human review required" height="104"></picture>

> [!WARNING]
> Evaluation degraded: AI assessment unavailable

**Reviewers:** ` security `

<details>
<summary>Details</summary>

**Score:** 5, which alone is low; raised to medium by ` G7.security-paths `

<sub>Levels: low 0–19 · medium 20–49 · high 50+</sub>

| Factor | Points | Detail |
|---|--:|---|
| size | +5 | 60 lines |

a note

| Rule | Risk | File | Detail |
|---|---|---|---|
| ` G7.security-paths ` Security \*paths\* | medium | ` auth/login.go ` | matches "auth/\*\*" |

<details>
<summary>Not checked yet (2)</summary>

These rules are on, but priskinator can't check them yet, so a human reviewer should:

- ` G7.security-content `
- ` G9.test-skips `

</details>

<details>
<summary>Excluded from scoring (1)</summary>

- ` go.sum `

</details>

[How priskinator rates a PR](https://github.com/zendern/priskinator/blob/main/docs/verdict.md)

</details>
