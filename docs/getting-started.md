# Rate your first change

## 1. Install

priskinator needs `git`, plus [ast-grep](https://ast-grep.github.io) and [gitleaks](https://github.com/gitleaks/gitleaks) to read the changed code. Without those two, every change is rated high. Use the versions in [`mise.toml`](https://github.com/zendern/priskinator/blob/main/mise.toml).

With [Go](https://go.dev/dl/):

```sh
go install github.com/zendern/priskinator/cmd/priskinator@latest
```

## 2. Rate a branch

In a clone, on a branch with at least one commit:

```sh
priskinator evaluate
```

```text
risk: high
human review: required
evaluation: ok
triggers: repo.payments
required reviewers: payments

score: 0 points, low tier, low risk after floors
  size             +0 (5, band 0-50)  5 added and 0 removed lines in 1 file
  files            +0 (1, band 0-10)  1 file changed
  diffusion        +0 (1, band 0-2)  1 directory; change entropy 0.00
  complexity_delta -  not measured: complexity analysis is not available yet
  test_signal      +0 (5, band 0-20)  5 source lines changed with no test change

reasons:
  repo.payments: payments/charge.go: matches "payments/**"
```

This change is only 5 lines, so its score is low. It is rated high because it touches a path that the repository's policy watches.

If it says it can't find the remote's default branch, run `git remote set-head origin --auto` once.

## 3. Rate a pull request

```sh
export GH_TOKEN=$(gh auth token)
priskinator evaluate --pr 123
```

## Next

- [Understand the rating](verdict.md)
- [Write a policy](policy/write.md) for your repository
- [Set up the gate](setup.md) to rate every pull request
