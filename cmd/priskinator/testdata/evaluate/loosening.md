<picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/zendern/priskinator/main/assets/verdict/v1/high-low-0-review-dark.svg"><img src="https://raw.githubusercontent.com/zendern/priskinator/main/assets/verdict/v1/high-low-0-review-light.svg" alt="high merge risk, human review required" height="104"></picture>

**Reviewers:** ` platform `

<details>
<summary>Details</summary>

**Score:** 0, which alone is low; raised by a rule

<sub>Levels: low 0–19 · medium 20–49 · high 50+</sub>

| Rule | File | Detail |
|---|---|---|
| ` G2.gate-governance ` priskinator policy and prompts, trust policies, ownership and repository settings | ` .priskinator/policy.yaml ` | matches ".priskinator/\*\*" |
| ` policy-loosening ` | ` /limits/max_changed_lines ` | raises 5000 to 9000 |

<details>
<summary>Not checked yet (9)</summary>

These rules are on, but priskinator can't check them yet, so a human reviewer should:

- ` G7.security-content ` Security-sensitive logic changes found by content rules
- ` G8.base-image ` Container base image change
- ` G8.install-hooks ` Package install hooks (preinstall, install, postinstall, prepare)
- ` G8.new-dependency ` New direct dependency in a manifest
- ` G9.ci-escape-hatches ` CI escape hatch added (continue-on-error, \|\| true, --no-verify, ...)
- ` G9.snapshot-only ` Snapshot or golden files changed without a source change
- ` G9.suppressions ` Lint, type-check, or coverage suppression added
- ` G9.test-deletion ` Test file deleted or assertions removed
- ` G9.test-skips ` Test skipped or marked expected to fail

</details>

[How priskinator rates a PR](https://github.com/zendern/priskinator/blob/main/docs/verdict.md)

</details>
