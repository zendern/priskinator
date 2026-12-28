# Security policy

priskinator decides when a human must review a change, and other repositories pin it. A way around it matters to everyone who uses it, so please report one privately.

## Report a vulnerability

Use [**Report a vulnerability**](https://github.com/zendern/priskinator/security/advisories/new) on the Security tab. Don't open an issue or a pull request for it, and don't try it on a repository that isn't yours.

Please include the version or commit, what an attacker needs, and the smallest change or repository that shows it. A maintainer reads each report, but this is a small project with no guaranteed response time. You get credit in the advisory unless you'd rather not.

## What counts

- A change that should require human review and gets a verdict that says it doesn't, because the author hid something from priskinator or misled it.
- Anything in a pull request that runs code in the gate's job, changes the gate's own policy, or gets the gate's token.
- A check, label or comment from the gate that someone else can fake.
- A secret that priskinator found and then printed in a log, a verdict or an error.
- A release file or container image that doesn't match its source.

A rule that misses a pattern nobody tried to hide is a bug or an idea: please open an issue. The [threat model](docs/adr/0002-scope-and-threat-model.md) says what priskinator does and doesn't defend against.

## Supported versions

Before 1.0, only the latest release gets fixes. A fix is a new release, and the advisory names the first fixed version. Because the gate is pinned by commit, you get a fix only when you [upgrade](docs/setup.md#upgrade).
