# Calibration report: scoring past pull requests

This is the first calibration on past pull requests (phase 0 of ADR 0013). It
scores already merged pull requests with priskinator's defaults, marks the ones
that proved risky, and asks whether the thresholds should move.

**Recommendation: keep them where they are, medium at 20 points and high at
50.** In each of the five repositories, a higher score level had a higher share
of pull requests that were later reverted or fixed. Moving either threshold
trades reviews for catches, with no better point to stop at. The weak spots this
run found are elsewhere, and are listed under "What to look at next".

## What was scored

4,050 pull requests, scored on 2026-12-25 with
[`priskinator simulate`](adr/0032-simulate-reads-merged-prs-from-git.md) and
the default policy, which leaves common generated files out of the score. Every period ends on 2026-11-24, so each pull request had at
least 30 days in which a fix could follow. The periods differ in length because
the larger repositories merge much more and take longer to score.

| Repository | From | Pull requests | Last commit read |
|---|---|--:|---|
| cli/cli | 2026-01-24 | 566 | `0c8853fe5d5b` |
| vercel/next.js | 2026-10-10 | 768 | `9c3f3846e8aa` |
| grafana/grafana | 2026-10-31 | 1,192 | `b530a2d12817` |
| kubernetes/kubernetes | 2026-10-15 | 718 | `99bf58449c7b` |
| getsentry/sentry | 2026-11-14 | 806 | `de17df9872c9` |

A pull request counts as risky here when a later commit reverted it (14), or
when a commit that says it is a fix changed a line it wrote within 30 days
(191). Two were both, so 203 are risky.

priskinator's own 43 merged pull requests had no revert and no such fix, so they
can't test a threshold. They are used for the known cases below.

## Does a higher level mean more risk?

By score alone, yes, in every repository:

| Share that proved risky | Low (0 to 19) | Medium (20 to 49) | High (50 and up) |
|---|--:|--:|--:|
| cli/cli | 2.3% of 474 | 10.6% of 66 | 26.9% of 26 |
| vercel/next.js | 0.2% of 424 | 3.4% of 233 | 8.1% of 111 |
| grafana/grafana | 1.3% of 760 | 6.1% of 310 | 7.4% of 122 |
| kubernetes/kubernetes | 0.8% of 476 | 3.1% of 163 | 8.9% of 79 |
| getsentry/sentry | 6.9% of 535 | 21.9% of 228 | 44.2% of 43 |

The final level also counts triggers, which can only raise it:

| Share that proved risky | Low | Medium | High |
|---|--:|--:|--:|
| cli/cli | 1.8% of 332 | 2.0% of 50 | 9.8% of 184 |
| vercel/next.js | 0.3% of 383 | 2.9% of 239 | 6.8% of 146 |
| grafana/grafana | 1.4% of 633 | 5.5% of 345 | 4.7% of 214 |
| kubernetes/kubernetes | 0.9% of 462 | 3.0% of 168 | 8.0% of 88 |
| getsentry/sentry | 8.0% of 450 | 20.0% of 240 | 19.0% of 116 |

Medium and high are about level in Grafana and Sentry. Pull requests that are
high only because of a trigger proved risky 4.4% of the time (367 of them),
against 13.4% for those that score 50 or more (381). That does not make the
triggers wrong. They guard against things a revert or a quick fix rarely shows,
such as a weakened CI workflow.

Of the 203 risky pull requests, 147 (72%) were rated medium or high. The rest
are covered under "Risky pull requests rated low".

## Other thresholds

Score alone, all five repositories together:

| Medium at | High at | Low / medium / high | Risky in each | Risky ones at medium or above | At high |
|--:|--:|---|---|--:|--:|
| 10 | 50 | 50% / 41% / 9% | 2.0% / 6.8% / 13.4% | 80% | 25% |
| 15 | 50 | 59% / 31% / 9% | 2.2% / 7.8% / 13.4% | 74% | 25% |
| **20** | **50** | **66% / 25% / 9%** | **2.4% / 8.9% / 13.4%** | **69%** | **25%** |
| 25 | 50 | 74% / 17% / 9% | 2.7% / 10.4% / 13.4% | 60% | 25% |
| 30 | 50 | 77% / 14% / 9% | 3.0% / 10.5% / 13.4% | 54% | 25% |
| 20 | 40 | 66% / 19% / 15% | 2.4% / 8.5% / 12.3% | 69% | 36% |
| 20 | 60 | 66% / 27% / 7% | 2.4% / 8.9% / 15.0% | 69% | 20% |

Medium at 10 would catch 11 points more of the risky ones, and would move
another 16% of all pull requests out of low. High at 40 would catch 11 points
more at high for another 5% of pull requests. Both are reasonable for a team
that wants a stricter setting. Neither is clearly better as a default.

## What the factors add

- **Size does nearly all the work.** Take one risky and one other pull request
  at random: the full score ranks the risky one higher 74% of the time, and the
  number of changed lines alone does so 73% of the time. 50% is chance.
- **The test signal does not separate risk.** Changes that got 0, 5 and 15
  points for it proved risky 5.0%, 4.1% and 6.0% of the time.
- **Finer size bands would not help.** The share that proved risky was 7.0% at
  201 to 350 lines and 6.9% at 351 to 500. It was 12.8% both at 501 to 1,000
  lines and above that, so the last band's extra 15 points have no support here
  either.

## Risky pull requests rated low

56 of the 203: 36 in Sentry, 9 in Grafana, 6 in cli/cli, 4 in Kubernetes and 1
in Next.js. I went through the title and
opening lines of every follow-up, not the code. They fall into these groups:

- **Not a fault in the pull request (7).** The follow-up was a cleanup, a new
  lint rule or a feature with "fix" in its title: cli/cli #13967 and #14065,
  Sentry #131029, #131386, #131869, #132084 and #132134.
- **Reverted (3).** cli/cli #12596 and #12845, two small changes to the same
  error message handling, and Sentry #131441, which only touched tests.
- **Small change, real consequence (4).** Sentry #131767 changed one column in a
  database migration, and the next fix says it blocked a deploy. Kubernetes
  #142856 led to failed Pod creation, Next.js #100827 to a crash, and Sentry
  #131131 left dropped database connections in use. No size threshold
  finds these.
- **Follow-up on a small change (42).** Mostly wording, layout, metrics and edge
  cases, in changes of a few files.

## Known cases from our own repository

| Pull request | Level and score | Under these thresholds |
|---|---|---|
| #156, a comment and ADR text | High, 5 | Stays high, because the trigger for priskinator's own policy decides it. No threshold changes that. #157 covers comment-only edits. |
| #158, shared test helper | Medium, 40 | Stays medium. High at 40 would make a test-only refactor high. |
| #168, list merged pull requests | High, 50 | Stays high, exactly on the threshold. Recorded JSON test data counts in full toward its size. |
| #169, read a pull request's details | Medium, 35 | Stays medium, also pushed up by recorded test data. |

## What to look at next

1. **Database migrations.** The defaults have no rule for them, and #131767 shows
   that a small one, scoring 10, can stop a deploy. A path trigger could
   catch it.
2. **The test signal.** Drop it or measure it differently, once more
   repositories say the same.
3. **Test and recorded data lines.** They count in full toward size. This run
   did not measure them separately.

## How far to trust this

- "Fixed" is a guess. In cli/cli, 3 of 21 such marks were wrong, and many in
  Sentry are polish rather than faults.
- It also favours size: a pull request that wrote more lines has more for a
  later fix to touch. Reverts don't have that problem and point the same way
  (0.1% of low, 0.5% of medium, 0.8% of high), but there are only 14.
- Five busy open source projects are not your repository. The Sentry sample is
  only ten days, and its share of risky pull requests is several times the
  others'. Compare levels within a repository, not shares between them.
- The rules that read changed code did not run, because no rule packs shipped
  yet: security content, new dependencies, install hooks, base images and the
  G9 rules.
- No hotfix or incident labels were used, only git history.

## Run it again

The clone needs its full history for the period and the 30 days before it. A
shallow clone can silently hide pull requests and fixes.

```sh
git clone --single-branch https://github.com/cli/cli
priskinator simulate --repo cli --since 2026-01-24 --until 2026-11-24 --format csv
```
