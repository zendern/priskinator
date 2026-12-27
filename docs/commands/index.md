# All commands

| Command | Use it to |
|---|---|
| [`evaluate`](evaluate.md) | Rate a change |
| [`explain`](explain.md) | See why a change got its rating |
| [`test-policy`](test-policy.md) | Check the policy against example changes |
| [`gate`](gate.md) | Rate a pull request from CI |
| `version` | Print the version |

`priskinator <command> -h` lists every flag.

## Exit codes

| Code | Meaning |
|---|---|
| 0 | The command ran. A high rating is still a 0 |
| 1 | The change couldn't be rated, a policy test failed, or the result couldn't be written |
| 2 | Wrong flags |
