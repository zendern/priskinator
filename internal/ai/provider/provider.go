// Package provider defines how the AI assessment reaches a model. Each
// provider is a package under this one (ADR 0046).
package provider

import "context"

// Provider sends one request to one model at one provider.
//
// An implementation returns an error unless the model finished its answer: a
// refusal, a cut-off answer or a transport failure is never a Reply. It sends
// the request only to the endpoint and the model it was built with, with no
// fallback to another. It doesn't check the output against the schema; ai.Run
// does that for every provider.
type Provider interface {
	Complete(ctx context.Context, req Request) (Reply, error)
}

// Request is what the model is asked.
type Request struct {
	// System holds the instructions. No text from the pull request goes here.
	System string
	// Input is the material to assess, including untrusted text.
	Input string
	// Schema is the JSON Schema the answer must match.
	Schema []byte
	// MaxOutputTokens caps the answer, including any thinking.
	MaxOutputTokens int
}

// Reply is a finished answer.
type Reply struct {
	// Output is the model's text exactly as returned. It is untrusted.
	Output []byte
	// Model is the model that answered, as the provider names it.
	Model string
	// RequestID is the provider's own ID for the message, when it gives one.
	RequestID string
	Usage     Usage
}

// Usage is what the request used, in tokens.
type Usage struct {
	// InputTokens includes tokens read from or written to a cache.
	InputTokens int64
	// OutputTokens includes thinking.
	OutputTokens int64
}
