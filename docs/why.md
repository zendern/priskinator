# Why priskinator

AI writes code faster than people can review it. When every pull request gets the same attention, the risky ones get too little.

Rating each change by risk puts reviewers where they matter. It is also the first step to merging low-risk changes automatically, up to the risk a team accepts.

Teams under SOC 2, ISO 27001 or similar rules also have to show an auditor how each change was controlled. "An AI said it was fine" is hard to prove. So priskinator works like this:

- **The same change gets the same rating.** Fixed rules and a score you can add up decide, not a model.
- **Every rating shows its reasons**: the rules that fired, the files and the points.
- **The rules are under review too.** They live in the repository, and a pull request can't change the rules it is rated by.
- **When a check can't run, the rating goes up**, never down.

## Today and planned

| | Today | Planned |
|---|---|---|
| Rating | Fixed rules and a score | An optional AI pass that can raise a rating, never lower it |
| Merging | Advice. A person reviews every change | Automatic approval for kinds of low-risk change a team opts in to |
| Audit trail | A record of an evaluation, when you ask [`evaluate`](commands/evaluate.md) for one | Tamper-evident storage, and a record of each merge |

priskinator doesn't make anyone compliant. It gives you a consistent process, and evidence of how it ran.
