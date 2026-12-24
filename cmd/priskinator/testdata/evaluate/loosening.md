<picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/zendern/priskinator/main/assets/verdict/v1/high-low-0-review-dark.svg"><img src="https://raw.githubusercontent.com/zendern/priskinator/main/assets/verdict/v1/high-low-0-review-light.svg" alt="high merge risk, human review required" height="104"></picture>

| Human review | required |
|:--|:--|
| **Set by** | a policy rule (score: low) |
| **Score** | 0 (medium from 20, high from 50) |
| **Triggers** | ` G2.gate-governance ` (priskinator policy and prompts, trust policies, ownership and repository settings), ` policy-loosening ` |
| **Reviewers** | ` platform ` |

<details>
<summary>Score breakdown</summary>


<sub>Factors that added no points are hidden. [How priskinator scores a PR](https://github.com/zendern/priskinator/blob/main/docs/verdict.md)</sub>

</details>

<details>
<summary>Reasons (2)</summary>

| Rule | File | Detail |
|---|---|---|
| ` G2.gate-governance ` | ` .priskinator/policy.yaml ` | matches ".priskinator/\*\*" |
| ` policy-loosening ` | ` /limits/max_changed_lines ` | cannot raise 5000 to 9000 |

</details>
