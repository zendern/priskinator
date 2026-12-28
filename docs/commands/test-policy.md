# test-policy

Runs the tests in `.priskinator/tests/` against the policy on disk. [Test a policy](../policy/test.md) shows how to write them.

```sh
priskinator test-policy
```

```text
ok    a docs change stays low
ok    a one-line migration is at least medium
ok    a small payments change still goes to the payments team

3 passed, 0 failed
```

It exits 1 when a test fails, when the policy is invalid, and when there are no tests.

| Flag | Meaning |
|---|---|
| `--repo` | The repository, if it isn't the current folder |
| `--policy` | Another policy file, to try a change without touching the real one |
| `--tests` | Another folder of tests |
| `--org-policy` | An [organization baseline](../policy/reference.md#organization-baseline) |
