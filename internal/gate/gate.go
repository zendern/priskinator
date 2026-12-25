// Package gate runs one gate evaluation for a GitHub repository: it finds the
// pull requests a commit belongs to, evaluates the change with the engine and
// renders the verdict (ADR 0022, ADR 0029). `priskinator gate` runs it.
//
// It takes only a commit ID from the event that started it. Everything else
// comes from GitHub or from the repository's git objects, because a pull
// request can change what its own workflow reports.
package gate

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"time"

	"github.com/zendern/priskinator/internal/engine"
	"github.com/zendern/priskinator/internal/forge/github"
	"github.com/zendern/priskinator/internal/report"
	"github.com/zendern/priskinator/internal/verdict"
)

// maxWait is the most time one GitHub request may wait for a rate limit. The
// author is waiting for the check, so after this the gate fails instead.
const maxWait = time.Minute

// Request says what to evaluate and where its inputs are.
type Request struct {
	// Repository is the GitHub repository, as owner/name.
	Repository string
	// HeadSHA is the full ID of the commit the event was about.
	HeadSHA string
	// Dir is a full clone of the repository that has HeadSHA and the default
	// branch's current commit. Nothing in it is checked out or run.
	Dir string
	// OrgPolicyPath is the org baseline policy file, or empty for none.
	OrgPolicyPath string
	// AstGrep is the ast-grep binary for the content rules; empty means
	// ast-grep on PATH.
	AstGrep string
	// ToolVersion is the priskinator version, recorded in the verdict.
	ToolVersion string
	// Format is how Run writes the verdict.
	Format report.Format
	// Getenv reads the GitHub token from the environment. Callers pass
	// os.Getenv.
	Getenv func(string) string
	// Transport sends the GitHub requests; nil means the default one.
	Transport http.RoundTripper
}

// Result is what one run decided.
type Result struct {
	// Pulls are the numbers of the pull requests the verdict is for. When it
	// is empty the commit is not the head of an open pull request into the
	// default branch: nothing was evaluated and Verdict is the zero value.
	Pulls []int
	// Verdict is the engine's verdict, failed closed on any error.
	Verdict verdict.Verdict
}

// commitID matches a full SHA-1 or SHA-256 commit ID. Anything else could name
// a branch, which can move between the lookup and the evaluation.
var commitID = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

// Run evaluates the pull requests whose head is req.HeadSHA and writes the
// verdict to w. Pull requests into other branches are ignored, because a check
// belongs to the commit: one earned against another branch would still count
// after a retarget (ADR 0029).
//
// An error means no verdict could be written, so the caller must not report
// success.
func Run(ctx context.Context, w io.Writer, req Request) (Result, error) {
	repo, err := github.ParseRepo(req.Repository)
	if err != nil {
		return Result{}, err
	}
	if !commitID.MatchString(req.HeadSHA) {
		return Result{}, fmt.Errorf("head %q is not a full commit ID", req.HeadSHA)
	}
	client, err := github.New(github.Options{
		Token: github.TokenFromEnv(req.Getenv), MaxWait: maxWait, Transport: req.Transport,
	})
	if err != nil {
		return Result{}, err
	}
	base, err := client.DefaultBranch(ctx, repo)
	if err != nil {
		return Result{}, err
	}
	pulls, err := client.OpenPulls(ctx, repo, base.Name, req.HeadSHA)
	if err != nil {
		return Result{}, err
	}
	if len(pulls) == 0 {
		return Result{}, nil
	}
	var res Result
	for _, p := range pulls {
		res.Pulls = append(res.Pulls, p.Number)
	}
	res.Verdict = engine.Evaluate(ctx, evaluation(req, base.SHA))
	if err := report.Write(w, req.Format, res.Verdict); err != nil {
		return res, fmt.Errorf("write verdict: %w", err)
	}
	return res, nil
}

// evaluation is the engine request for req's change against tip, the default
// branch's current commit. Every pull request Run finds has the same head and
// base, so one evaluation serves them all. The base is the branch's tip, not
// the commit recorded on the pull request, which can be older and hold an older
// policy.
func evaluation(req Request, tip string) engine.Request {
	return engine.Request{
		Repo: req.Dir, Base: tip, Head: req.HeadSHA, FromMergeBase: true,
		OrgPolicyPath: req.OrgPolicyPath, AstGrep: req.AstGrep, ToolVersion: req.ToolVersion,
	}
}
