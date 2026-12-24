### 🔴 high risk · human review required

<picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/zendern/priskinator/main/assets/verdict/v1/high-dark.svg"><img src="https://raw.githubusercontent.com/zendern/priskinator/main/assets/verdict/v1/high-light.svg" alt="high risk" height="64"></picture>

| | |
|---|---|
| **Set by** | a trigger (the score alone is low risk) |
| **Score** | ⬜⬜⬜⬜⬜⬜⬜⬜⬜⬜⬜⬜ 0 |
| **Triggers** | ` G2.gate-governance ` (priskinator policy and prompts, trust policies, ownership and repository settings), ` policy-loosening ` |
| **Reviewers** | ` platform ` |

<details>
<summary>Score breakdown</summary>

Each square is 5 points. Medium starts at 20 and high at 50.

<sub>Factors that added no points are hidden. [How priskinator scores a PR](https://github.com/zendern/priskinator/blob/main/docs/verdict.md)</sub>

</details>

<details>
<summary>Reasons (2)</summary>

| Rule | File | Detail |
|---|---|---|
| ` G2.gate-governance ` | ` .priskinator/policy.yaml ` | matches ".priskinator/\*\*" |
| ` policy-loosening ` | ` /limits/max_changed_lines ` | cannot raise 5000 to 9000 |

</details>
