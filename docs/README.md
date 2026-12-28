<div class="logo" align="center">
<picture>
  <source media="(prefers-reduced-motion: reduce) and (prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/zendern/priskinator/main/assets/logo/logo-dark.svg">
  <source media="(prefers-reduced-motion: reduce)" srcset="https://raw.githubusercontent.com/zendern/priskinator/main/assets/logo/logo-light.svg">
  <source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/zendern/priskinator/main/assets/logo/logo-animated-dark.svg">
  <img src="https://raw.githubusercontent.com/zendern/priskinator/main/assets/logo/logo-animated-light.svg" alt="priskinator logo: glasses, a raised eyebrow and a green, amber and red mouth" width="160" height="160">
</picture>
</div>

# priskinator

priskinator rates the merge risk of a pull request as low, medium or high, and names who should review it. The same change always gets the same answer, and every rating says why.

AI writes code faster than people can review it. Risk ratings show reviewers where to look first, and are the first step to merging low-risk changes automatically. Audited teams also need to prove how each change was controlled, which takes fixed rules and a record. [Why priskinator](why.md) says more.

| I want to | Go to |
|---|---|
| Try it on my machine | [Rate your first change](getting-started.md) |
| Rate every pull request in a repository | [Set up the gate on GitHub](setup.md) |
| Understand a rating | [How a pull request is rated](verdict.md) |
| Change the rules for my repository | [Write a policy](policy/write.md) |
| Check that my rules do what I meant | [Test a policy](policy/test.md) |
| Look up a command | [All commands](commands/index.md) |

priskinator is early. Until 1.0, any release may change a format. It advises: every change still needs a human review, whatever its rating.

The reasons behind the design are in the [decision records](https://github.com/zendern/priskinator/blob/main/docs/adr/README.md).
