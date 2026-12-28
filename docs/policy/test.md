# Test a policy

A test is a made-up change and the rating it should get. If someone later loosens the policy, the test fails.

## 1. Write a test

Put each test in its own YAML file in `.priskinator/tests/`. This one says that payments changes go to the payments team:

```yaml
{{#include ../examples/shop/.priskinator/tests/payments.yaml}}
```

Also test what should stay low, so the policy doesn't grow to catch everything:

```yaml
{{#include ../examples/shop/.priskinator/tests/docs.yaml}}
```

## 2. Run them

```sh
priskinator test-policy
```

```text
ok    a docs change stays low
ok    a one-line migration is at least medium
ok    a small payments change still goes to the payments team

3 passed, 0 failed
```

The tests read the policy file as it is on disk, so you can run them before you commit.

If someone lowers `repo.payments` to `low`, the test says so and the command exits 1:

```text
FAIL  a small payments change still goes to the payments team (.priskinator/tests/payments.yaml)
        risk: got "low", want "high"
```

## 3. Run them in CI

Add `priskinator test-policy` as a step in a job that has priskinator installed.

## What a test can say

Under `change.files`, each file takes:

| Key | Meaning |
|---|---|
| `path` | The file. Required |
| `added`, `removed` | How many lines changed |
| `status` | `added`, `modified`, `deleted`, `renamed`, `copied` or `type_changed` |
| `old_path` | The old name. Required for `renamed` and `copied` |
| `comment_only` | `true` if only comments changed |
| `test` | `true` if it is a test file, for floors with `skip_tests` |

Under `expect`, set at least one. Anything you leave out isn't checked:

| Key | Passes when |
|---|---|
| `risk` | The rating is exactly this |
| `triggers` | All of these rules fired. Others may too |
| `triggers_absent` | None of these rules fired |
| `reviewers` | All of these teams are asked. Others may be too |
| `points` | Each factor scored this, such as `{size: 5}` |

No code is read, so rules that look inside files need their findings given:

```yaml
name: a skipped test needs a look
change:
  files:
    - {path: cart/cart_test.go, added: 1}
content:
  findings:
    - {rule: G9.test-skips, path: cart/cart_test.go, line: 12}
expect:
  risk: medium
  triggers: [G9.test-skips]
```
