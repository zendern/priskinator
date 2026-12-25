package gate

import (
	"context"
	"fmt"

	"github.com/zendern/priskinator/internal/broker"
	"github.com/zendern/priskinator/internal/forge/github"
	"github.com/zendern/priskinator/internal/report"
	"github.com/zendern/priskinator/internal/verdict"
)

// Mode is how much weight the posted check carries (ADR 0013).
type Mode string

const (
	// Shadow always posts neutral and nothing else, so nobody has to act on it.
	Shadow Mode = "shadow"
	// Advisory shows the result, on the pull request too, but never blocks a review that is still due.
	Advisory Mode = "advisory"
	// Enforcing keeps the check pending until the review the verdict asks for
	// is done, for a repository that requires the check.
	Enforcing Mode = "enforcing"
)

// ParseMode returns the mode named s, and false when there is none.
func ParseMode(s string) (Mode, bool) {
	switch m := Mode(s); m {
	case Shadow, Advisory, Enforcing:
		return m, true
	default:
		return "", false
	}
}

// Publish says how to post the verdict. The values must come from the gate's
// caller on the default branch, never from the pull request (ADR 0017).
type Publish struct {
	Mode Mode
	// CheckName is the check run's name, which a branch rule can require.
	CheckName string
	// Broker selects where the token that posts the check comes from. Run
	// fills in its Getenv and Transport from the request.
	Broker broker.Config
}

// conclusion is the check result for v. Only a verdict that says human review
// is optional can pass; anything else waits for a person.
func (m Mode) conclusion(v verdict.Verdict) github.Conclusion {
	if m == Shadow {
		return github.Neutral
	}
	if v.EvaluationFailed() {
		return github.Failure
	}
	if v.HumanReview == verdict.HumanReviewOptional {
		return github.Success
	}
	if m == Advisory {
		return github.Neutral
	}
	return github.Pending
}

// publisher returns a client that posts as the broker's App. Its token is
// separate from the one the gate reads with.
func publisher(ctx context.Context, req Request) (*github.Client, error) {
	cfg := req.Publish.Broker
	cfg.Getenv, cfg.Transport = req.Getenv, req.Transport
	provider, err := broker.New(cfg)
	if err != nil {
		return nil, err
	}
	token, err := provider.Token(ctx, req.Repository)
	if err != nil {
		return nil, err
	}
	return github.New(github.Options{Token: token.Reveal(), MaxWait: maxWait, Transport: req.Transport})
}

// check is the check run for v.
func (p Publish) check(head string, v verdict.Verdict) github.Check {
	return github.Check{
		Name: p.CheckName, HeadSHA: head, Conclusion: p.Mode.conclusion(v),
		Title: fmt.Sprintf("%s (%s)", report.Title(v), p.Mode), Summary: report.MarkdownText(v),
	}
}
