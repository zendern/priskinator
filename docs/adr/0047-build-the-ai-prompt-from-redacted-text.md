---
status: accepted
date: 2026-12-28
decision-makers: Nathan Zender
---

# Build the AI prompt in one place, from text gitleaks has cleaned

Implements ADR 0008 (Contract and Safety rules). Builds on ADR 0039, which runs gitleaks as a binary, so the library issue #57 names isn't used.

## Context and Problem Statement

ADR 0008 says secrets are removed before anything is sent to a model, that text from the pull request is wrapped and labeled, and that prompts are policy files. `G7.secrets` can't do the first: it looks only at added lines, leaves out what the base accepted, and never gives out where the secret was. Where does the prompt come from, how is it built, and how do we know no secret gets past?

## Decision Drivers

- A secret must not reach a provider, even one this repository has accepted.
- Text in a pull request must not pass for instructions (threat T8).
- The same change must give the same prompt, so that its hash identifies it (ADR 0008).
- Fail closed (ADR 0003).

## Considered Options

1. Remove secrets from the finished prompt
2. Remove secrets from each whole file and text, then build the prompt from the result

## Decision Outcome

Chosen option: "Remove secrets from each whole file and text, then build the prompt from the result", because gitleaks needs a whole file: the diff may hold only the middle lines of a private key.

**Secrets**

- `content.RedactSecrets` runs gitleaks over both sides of every changed file and over every other text in the prompt, including paths and the policy's own words.
- It uses gitleaks' built-in rules and the repository's rules together, and ignores what the repository accepted. A setting can add secrets to remove, but can't keep one in.
- A secret found anywhere is removed everywhere. Where gitleaks reports one that isn't in the text as such, because it decoded it first, the whole line goes.
- `ai.Run` takes only a `Prompt`, and only `ai.Assemble` makes one. If gitleaks fails, there is no prompt.
- A secret in the title, the description or the linked issue is returned with the prompt, so that `G7.secrets` can fire for it. #58 does that.

**Instructions**

- The built-in instructions are `internal/ai/prompts/assess.v1.md`, part of the binary. This repository's policy watches them with `G2.gate-governance`.
- A repository can add guidance in `.priskinator/prompts/assess.md`, which the default G2 rule already covers. It is read from the base branch and added after the built-in instructions. It can't replace them, or a repository could switch off an assessment its org requires.

**Input**

- Only the policy's rules and sensitive paths stand on their own. Everything that comes from the pull request or quotes it is inside a tag named after a hash of that text. A pull request can't contain its own hash, so it can't end the tag, and the same text always gives the same tag.
- The diff shows five lines around each change, and line numbers, so an answer can point to a line.
- The prompt has a SHA-256 for the instructions and one for the input, for the evidence record and the cache.

### Consequences

- Good, because sending text that wasn't cleaned doesn't compile.
- Good, because a removed secret still shows the model that something was there.
- Bad, because gitleaks misses some secrets, such as weak passwords, and by default skips some files, such as lockfiles. Those are sent as they are.
- Bad, because gitleaks runs two to four more times when the AI is on, for about half a second each.
- Bad, because wrapping only makes prompt injection harder. What limits the damage is that the AI can't lower a rating (ADR 0003).

### Confirmation

- `internal/ai/prompt_test.go` puts a secret in every place the prompt is made from, with settings that accept them all, and checks what a fake provider receives.
- `internal/content/redact_test.go` covers private keys, encoded secrets, a secret repeated in another file, and the repository's settings.

## Pros and Cons of the Options

### Remove secrets from the finished prompt

- Good, because it is one scan.
- Bad, because it misses a secret of which the diff shows only a part, and rules that depend on the file's path.

### Remove secrets from each whole file and text

- Good, because gitleaks sees what it would see in the repository.
- Bad, because it needs both sides of every changed file.
