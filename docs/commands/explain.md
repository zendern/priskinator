# explain

Rates a change like [`evaluate`](evaluate.md), then shows each rule that fired and the whole policy that applied.

```sh
priskinator explain
priskinator explain --pr 123
```

```text
risk: high
human review: required
evaluation: ok

rules that fired: 1

  repo.payments
    Code that charges cards
    risk: high, reviewers: payments
    - payments/charge.go: matches "payments/**"

policy layers:
  built-in defaults: priskinator v0.1.0
  org baseline: none
  repo policy: sha256 f80f745ca75169b7238dc5259b63c0ab80e099cb6ee81832306cb22de2ba7f78
```

After that comes the effective policy: the defaults, the organization baseline and the repository's policy combined. Use it to check that a setting took effect.

It takes the same flags as `evaluate`, except `--format`, `--evidence-dir` and `--change-id`.
