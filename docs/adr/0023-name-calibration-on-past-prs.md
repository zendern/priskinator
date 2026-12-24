---
status: accepted
date: 2026-12-24
decision-makers: Nathan Zender
---

# Call rollout phase 0 "calibration on past PRs", not "backtest"

Amends ADR 0007 (Consequences, third bullet; Confirmation, second bullet), ADR 0011 (Components, Delivery row) and ADR 0013 (title; Phases, phase 0 row; Data we do not have yet, first bullet). Only the names change; every decision stays as it was.

## Context and Problem Statement

ADR 0007, ADR 0011 and ADR 0013 call rollout phase 0 the "backtest" and the stand-in risk labels it uses "proxy labels". Both are trading and statistics jargon. A reader who meets "backtest report" or "proxy risk labels for backtesting" in an issue or a doc can't tell what the work does: score a repository's already-merged PRs with priskinator, mark the PRs that later proved risky, compare the two, and set the first thresholds. What should these things be called?

## Decision Drivers

- A name should say what the work does to someone who hasn't read ADR 0013.
- One vocabulary across code, CLI help, docs, ADRs and issues, so a search finds every use.
- Accepted ADRs are not rewritten (ADR 0001, ADR 0018).

## Considered Options

1. Keep "backtest" and "proxy labels", and explain them where they first appear
2. Rename to plain descriptions, and keep the CLI command `simulate`
3. Rename everything, including the planned `simulate` command

## Decision Outcome

Chosen option: "Rename to plain descriptions, and keep the CLI command `simulate`", because the new names explain themselves, while `simulate` already says what the command does: it simulates the gate over past PRs without posting anything.

### Vocabulary

| Old term | New term | Meaning |
|---|---|---|
| backtest, backtesting (rollout phase 0) | calibration on past PRs | Score a repository's already-merged PRs, compare the scores with what happened, and set the first thresholds |
| backtest report | calibration report | The write-up of that comparison, with the thresholds it proposes |
| proxy labels, proxy risk labels | risky-PR labels | Marks on past PRs that later proved risky (reverts, changes a later fix had to correct, hotfix or incident labels), standing in for incident data we don't have yet |
| `priskinator simulate` | unchanged | The CLI command that scores past PRs offline |

### Replacement text

- **ADR 0007, Consequences, third bullet:** "Bad, because hand-set weights start as guesses. Calibration on past PRs and incidents (ADR 0013) tunes them."
- **ADR 0007, Confirmation, second bullet:** "A calibration report (ADR 0013) showing tier distribution and incident-linked PRs by tier before enforcement."
- **ADR 0011, Components, Delivery row:** "CLI: local use, policy development, and calibration on past PRs (`explain`, `test`, `simulate`)." The rest of the row is unchanged.
- **ADR 0013, title:** "Rollout and calibration: calibrate on past PRs, shadow, advise, enforce".
- **ADR 0013, Phases, phase 0 row:** the phase is named "0. Calibrate on past PRs", and "proxy labels" reads "risky-PR labels"; the behavior and exit criteria are unchanged.
- **ADR 0013, Data we do not have yet, first bullet:** "Risky-PR labels for calibration on past PRs", with the same three sources.

### Consequences

- Good, because issues, docs and code comments say what the work does.
- Good, because the CLI keeps its planned command name, so nothing in the design moves.
- Bad, because the old terms stay in the amended ADRs for history, so a reader can meet both. The vocabulary table and the section notes map one to the other.

### Confirmation

- `git grep -i backtest` matches only the amended ADRs' original text and notes, this ADR, and its row in the ADR index.
- Issues for rollout phase 0 (epic M2) use the new terms.

## More Information

- ADR 0013: the rollout phases and the data the first phase needs.
- ADR 0018: how part of an accepted ADR is amended.
