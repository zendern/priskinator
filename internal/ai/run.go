package ai

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/zendern/priskinator/internal/ai/provider"
)

// Request is one assessment to run.
type Request struct {
	// System holds the instructions. No text from the pull request goes here.
	System string
	// Input is the material to assess, with secrets already removed.
	Input string
	// MaxOutputTokens caps the answer, including any thinking.
	MaxOutputTokens int
	// Timeout covers the whole call, retries included.
	Timeout time.Duration
}

// Result is one run of the model.
type Result struct {
	// Assessment is the zero value when Run returns an error.
	Assessment Assessment
	// Reply is the provider's answer. It is also set when the answer didn't
	// match the schema, so that the run can be recorded.
	Reply   provider.Reply
	Latency time.Duration
}

// Run asks p for an assessment and checks the answer against the schema,
// whatever the provider promised about its format. Any failure is an error,
// never an assessment that found nothing (ADR 0003).
func Run(ctx context.Context, p provider.Provider, req Request) (Result, error) {
	if req.System == "" || req.Input == "" {
		return Result{}, errors.New("AI assessment: no instructions or no input")
	}
	if req.MaxOutputTokens <= 0 || req.Timeout <= 0 {
		return Result{}, errors.New("AI assessment: needs an output token cap and a timeout")
	}
	ctx, cancel := context.WithTimeout(ctx, req.Timeout)
	defer cancel()
	start := time.Now()
	reply, err := p.Complete(ctx, provider.Request{
		System: req.System, Input: req.Input, Schema: assessmentSchema, MaxOutputTokens: req.MaxOutputTokens,
	})
	result := Result{Reply: reply, Latency: time.Since(start)}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return result, fmt.Errorf("AI assessment: no answer within %s: %w", req.Timeout, context.DeadlineExceeded)
	}
	if err != nil {
		return result, fmt.Errorf("AI assessment: %w", err)
	}
	if result.Assessment, err = parse(reply.Output); err != nil {
		return result, fmt.Errorf("AI assessment: invalid output: %w", err)
	}
	return result, nil
}
