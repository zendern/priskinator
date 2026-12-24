---
status: accepted
date: 2026-12-24
decision-makers: Nathan Zender
---

# Only the org baseline approves where AI assessment sends source code and which models run

Amends ADR 0008 (Decision Outcome, the "configuration only" paragraph), ADR 0010 (Format and validation, the illustrative repo policy's `ai` block) and ADR 0020 (Decision Outcome, the bullet on fields only the built-in defaults set).

## Context and Problem Statement

ADR 0008 says the AI stays off "until an organization configures a provider in its policy, so no source code leaves the organization's boundary without an explicit opt-in". The code followed ADR 0010 instead: a repo policy could set `ai.provider`, `ai.model` and `ai.endpoint` whenever the org baseline left them unset, and with no org baseline at all. A repo could therefore send its source code to any OpenAI-compatible endpoint by merging a `.priskinator/policy.yaml`. ADR 0008 treats the LLM provider as a supplier under SOC 2 CC9.2 and ISO 27001 A.5.19 to A.5.23, so a repo was choosing a supplier without org sign-off (#119). Who may turn the AI on and choose where code goes?

## Decision Drivers

- Choosing a supplier is a vendor-risk decision the organization makes (ADR 0008).
- Fail closed (ADR 0003): with no org baseline, no code leaves.
- Tighten-only stays the rule for everything else (ADR 0010, ADR 0020).
- What vendor review approves is a list of named suppliers, not a yes/no.

## Considered Options

1. Keep today's behaviour: a repo may choose any provider the org left open
2. A boolean in the org baseline, such as `repo_may_choose_provider`
3. Separate org lists of allowed providers and allowed endpoints
4. An org default plus an allow list of providers, each with its allowed models and endpoints

## Decision Outcome

Chosen option: "An org default plus an allow list of providers, each with its allowed models and endpoints", because it matches what vendor review and budget owners approve: named suppliers, and which models may run there. An org can allow only cheap models, or every model it is willing to pay for, across many providers. A boolean would let a repo pick any OpenAI-compatible endpoint again, and separate lists can't say which models go with which provider.

Replacement for ADR 0008, the "configuration only" paragraph:

Provider, model, endpoint, and data-handling mode are configuration only. The project ships no default provider or model, and the code names no model. Only the org baseline approves where code is sent and what runs there:

```yaml
# org baseline
ai:
  provider: bedrock          # default
  model: cheap-model         # default
  allowed:                   # what a repo may choose instead
    - provider: bedrock
      models: [cheap-model, mid-model]
    - provider: anthropic
      models: [cheap-model, big-model]
    - provider: openai-compatible
      models: [local-model]
      endpoints: ["https://llm.corp.example"]
```

With no org baseline, or one that approves no provider, a repo cannot turn the AI on or set a provider, model or endpoint, so no source code leaves the organization's boundary without an explicit opt-in.

Rules for a repo policy:

- `ai.enabled: true` is refused unless the org baseline already turns the AI on or approves a provider (a default `ai.provider` or any `ai.allowed` entry).
- The repo's resulting provider, model and endpoint must be the org's defaults, or a provider in `ai.allowed` with one of that entry's models and, when an endpoint is set, one of that entry's endpoints. Endpoints match exactly; host or prefix matching would let `https://llm.corp.example.attacker.com` through. A model or endpoint does not carry over when the provider changes, so a repo switching provider must pick a model that provider allows.
- `ai.allowed` in a repo policy may only drop providers, models or endpoints the org lists. Narrowing is a tightening; adding is refused.
- Each refusal is a weakening that is never applied, whichever layer set the field, and fires `policy-weakening-attempt`. Its message names what was chosen and what the org allows; where nothing is approved, it says to set `ai.provider` or `ai.allowed` in the org baseline.
- An org baseline that lists the same provider twice is invalid.

Replacement for ADR 0020, the bullet on fields only the built-in defaults set: fields only the built-in defaults set can be loosened by the repo, as ADR 0020 describes, except the AI supplier fields above, which only the org baseline can open.

Replacement for ADR 0010's illustrative repo policy `ai` block: a repo enables the AI only where the org baseline approves a provider, for example `ai: {enabled: true}` under the baseline above, or `ai: {enabled: true, provider: anthropic, model: big-model}` to pick from its list.

### Consequences

- Good, because a repo can no longer send code to a supplier the org hasn't approved.
- Good, because the refusal names the fix: an org baseline setting.
- Bad, because a single-repo user must publish an org baseline, even a minimal one, to use the AI.

### Confirmation

`internal/policy` tests cover each AI field with an org-set case, an allowed switch, a refused switch, a no-org case that is refused rather than applied, the endpoint prefix bypass, a provider switch without a model, the message wording, and repo attempts to widen the allow list. Schema tests reject unknown providers, entries without models, plain-HTTP endpoints, duplicates and unknown keys.

## Pros and Cons of the Options

### Keep today's behaviour

- Good, because it needs no change.
- Bad, because any repo can choose any supplier.

### A boolean

- Good, because it is one setting.
- Bad, because once on, a repo can choose any endpoint.

### Separate provider and endpoint lists

- Good, because they name approved suppliers.
- Bad, because they can't say which models may run where, so an org can't limit cost.

### Default plus a per-provider allow list

- Good, because it names exactly what vendor review and budget owners approved.
- Bad, because the org must keep the model lists up to date as providers ship new models.

## More Information

- Issue #119. The issue proposed this as ADR 0020; that number was already taken.
- ADR 0018: how an accepted ADR is amended.
