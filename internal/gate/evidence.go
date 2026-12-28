package gate

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/zendern/priskinator/internal/broker"
	"github.com/zendern/priskinator/internal/evidence"
	"github.com/zendern/priskinator/internal/evidence/sink"
	"github.com/zendern/priskinator/internal/evidence/sink/s3"
	"github.com/zendern/priskinator/internal/forge/github"
	"github.com/zendern/priskinator/internal/verdict"
)

// awsAudience is the audience AWS documents for GitHub's OIDC tokens.
const awsAudience = "sts.amazonaws.com"

// errNotStored takes the verdict's place when its evidence was not stored. The
// check is public where the repository is, so it leaves out the store's answer,
// which can name an account.
var errNotStored = errors.New("the evidence record could not be stored; the gate's log says why")

// Evidence says where to store a record of each verdict that is posted. The
// values must come from the gate's caller on the default branch, never from the
// pull request (ADR 0043).
type Evidence struct {
	// Bucket, Region, Role, Endpoint, STSEndpoint and RetentionDays are as in
	// s3.Config.
	Bucket, Region, Role, Endpoint, STSEndpoint string
	RetentionDays                               int
	// Audience is the audience the store expects in the job's OIDC token.
	// Empty means the one AWS uses.
	Audience string
}

// open returns the store e describes, for the job req runs in.
func (e Evidence) open(req Request) (sink.Sink, error) {
	return s3.New(s3.Config{
		Bucket: e.Bucket, Region: e.Region, Role: e.Role, Endpoint: e.Endpoint, STSEndpoint: e.STSEndpoint,
		RetentionDays: e.RetentionDays, Session: "run-" + req.Getenv("GITHUB_RUN_ID"), Transport: req.Transport,
		IdentityToken: func(ctx context.Context) (string, error) {
			token, err := broker.IdentityToken(ctx, req.Getenv, req.Transport, cmp.Or(e.Audience, awsAudience))
			return token.Reveal(), err
		},
	})
}

// store writes a record of v for each of pulls, before the check is posted, so
// no check stands without evidence.
func store(ctx context.Context, s sink.Sink, req Request, pulls []github.PullRequest, v verdict.Verdict) error {
	at, run := time.Now(), evidence.DetectRun(req.Getenv)
	for _, p := range pulls {
		r, err := evidence.NewEvaluation(evidence.Evaluation{
			Host: Host, Repo: req.Repository, ChangeID: strconv.Itoa(p.Number), At: at, Run: run, Verdict: v,
		})
		if err == nil {
			err = s.Put(ctx, r)
		}
		if err != nil {
			return fmt.Errorf("pull request %d: %w", p.Number, err)
		}
	}
	return nil
}
