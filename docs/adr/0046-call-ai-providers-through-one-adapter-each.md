---
status: accepted
date: 2026-12-28
decision-makers: Nathan Zender
---

# Call each AI provider through its own adapter, and check every answer in one place

Implements ADR 0008 (Initial provider adapters and Contract).

## Context and Problem Statement

ADR 0008 wants one assessment that works the same with Claude, Amazon Bedrock, Google Vertex AI and any OpenAI-compatible endpoint. ADR 0025 says the org's policy alone decides which model runs and where the code goes. Providers' SDKs read addresses, headers and credentials from the environment, follow redirects, and can fall back to another model. What does an adapter do, what is shared, and how do we call each provider?

## Decision Drivers

- Source code goes only to the endpoint and the model the policy names (ADR 0025).
- Anything but a finished, valid answer is an AI error (ADR 0003).
- Adding a provider doesn't change how answers are checked.
- Few dependencies.

## Considered Options

1. The provider's own Go SDK, inside one adapter package per provider
2. Our own HTTP client for every provider
3. A library that covers many providers

## Decision Outcome

Chosen option: "The provider's own Go SDK, inside one adapter package per provider", because the SDK follows the provider's API versions, retries and sign-in, and the adapter can turn off everything that would act outside the policy. A provider without a suitable SDK can use plain HTTP behind the same interface.

What an adapter does (`internal/ai/provider/<name>`):

- It is built with one model and one https endpoint from the policy. Only the credential comes from the environment.
- It follows no redirect and never falls back to another model, even when the provider offers that for refused requests.
- It returns an answer only when the model finished it. A refusal, an answer cut off at the token cap and any stop reason it doesn't know are errors.
- Its errors never hold the request, the credential or the model's text. A message from the provider is shortened and quoted.
- Amazon Bedrock and Google Vertex AI have no default endpoint, because the endpoint decides the region. A Bedrock endpoint is a `bedrock-runtime` host, and the region is read from it. A Vertex AI endpoint goes on to the project and location: `https://aiplatform.googleapis.com/v1/projects/<project>/locations/<location>`. Region and project variables in the environment are ignored.
- It sets no effort, thinking or sampling options. Which ones a model accepts differs, so they wait for the evaluation set (#59).

The first four adapters:

| `ai.provider` | Models | Called through | Credential |
|---|---|---|---|
| `anthropic` | Claude | Anthropic's SDK | `ANTHROPIC_API_KEY` |
| `bedrock` | Claude | Anthropic's SDK, on `bedrock-runtime`, which serves every Claude model | The AWS default chain, or `AWS_BEARER_TOKEN_BEDROCK` |
| `vertex` | Claude | Anthropic's SDK | Google's Application Default Credentials |
| `openai-compatible` | Any | Plain HTTP to `/chat/completions` | `OPENAI_API_KEY`, if the server needs one |

`openai-compatible` uses plain HTTP because OpenAI's SDK follows OpenAI, and the adapter needs only the fields every such server knows. OpenAI and Azure OpenAI get the output cap as `max_completion_tokens`, everyone else as `max_tokens`. Other vendors' models on Bedrock and Vertex AI use other APIs and are not supported.

What is shared (`internal/ai`):

- `Run` needs an output token cap and a timeout, and won't call a provider without them. The timeout covers the retries.
- One JSON Schema is sent to the provider and checked again on the answer, whatever the provider promises. It uses only keywords the providers accept, so number ranges and text lengths are checked in code.
- AI trigger IDs must start with `ai.`, so a model can't name a policy rule. `file` is empty and `line` is 0 when a reason is about the whole change.

### Consequences

- Good, because a new provider is one package and can't loosen the checks.
- Good, because an SDK stays in the adapters that need it, enforced by a depguard rule.
- Bad, because Anthropic's SDK brings the AWS and Google SDKs, and with them many indirect dependencies.
- Bad, because a refused or cut-off answer always costs a human review, even where another model would have answered.

### Confirmation

Every adapter passes the same contract tests (`internal/ai/provider/providertest`): a finished answer, one cut off, a refusal, no text, a refused request, an outage and a redirect. Each adapter's own tests check that the environment can't change where the request goes. Claude's tests replay a response for each stop reason. The schema tests cover missing, extra, mistyped and out-of-range values.

## Pros and Cons of the Options

### The provider's SDK

- Good, because the provider maintains it.
- Bad, because its defaults read the environment and must be turned off.

### Our own HTTP client

- Good, because it adds no dependency.
- Bad, because we would maintain retries, API versions and the cloud providers' request signing.

### A library for many providers

- Good, because it is one dependency.
- Bad, because a third party then sits between the policy and where the code goes, and it lags behind each provider's API.
