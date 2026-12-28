// Package gate runs one gate evaluation for a GitHub repository: it finds the
// pull requests a commit belongs to, evaluates the change with the engine,
// renders the verdict and posts it as a check run (ADR 0022, ADR 0029). `priskinator gate` runs it.
//
// It takes only a commit ID from the event that started it. Everything else
// comes from GitHub or from the repository's git objects, because a pull
// request can change what its own workflow reports.
package gate

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"time"

	"github.com/zendern/priskinator/internal/engine"
	"github.com/zendern/priskinator/internal/evidence/sink"
	"github.com/zendern/priskinator/internal/fetch"
	"github.com/zendern/priskinator/internal/forge/github"
	"github.com/zendern/priskinator/internal/report"
	"github.com/zendern/priskinator/internal/verdict"
)

// maxWait is the most time one GitHub request may wait for a rate limit. The
// author is waiting for the check, so after this the gate fails instead.
const maxWait = time.Minute

// Host is the git host the gate reads pull requests from.
const Host = "github.com"

// maxEvaluations is how often one run rates a change while the default branch
// keeps moving under it.
const maxEvaluations = 3

// Request says what to evaluate and where its inputs are.
type Request struct {
	// Repository is the GitHub repository, as owner/name.
	Repository string
	// HeadSHA is the full ID of the commit the event was about.
	HeadSHA string
	// Dir is a full clone of the repository that has HeadSHA and the default
	// branch's current commit. Nothing in it is checked out or run.
	Dir string
	// Fetch makes Run download those commits into a temporary repository and
	// read them there instead of in Dir, so the gate needs no checkout step
	// (ADR 0033).
	Fetch bool
	// OrgPolicyPath is the org baseline policy file, or empty for none.
	OrgPolicyPath string
	// AstGrep is the ast-grep binary for the content rules; empty means
	// ast-grep on PATH.
	AstGrep string
	// Gitleaks is the gitleaks binary that looks for secrets; empty means
	// gitleaks on PATH.
	Gitleaks string
	// ToolVersion is the priskinator version, recorded in the verdict.
	ToolVersion string
	// Format is how Run writes the verdict.
	Format report.Format
	// Getenv reads the GitHub token from the environment. Callers pass
	// os.Getenv.
	Getenv func(string) string
	// Transport sends the GitHub requests; nil means the default one.
	Transport http.RoundTripper
	// Publish says how to post the verdict as a check run; nil posts nothing.
	Publish *Publish
	// Evidence says where to store a record of the posted verdict; nil stores
	// none. It needs Publish.
	Evidence *Evidence
	// download replaces fetch.Commits in tests.
	download func(ctx context.Context, dir, url, token string, commits ...string) error
}

// Result is what one run decided.
type Result struct {
	// Pulls are the numbers of the pull requests the verdict is for. When it
	// is empty the commit is not the head of an open pull request that targets
	// the default branch: nothing was evaluated and Verdict is the zero value.
	Pulls []int
	// Verdict is the engine's verdict, failed closed on any error.
	Verdict verdict.Verdict
	// Posted is the conclusion of the check run posted, or empty for none.
	Posted string
	// Superseded is true when the pull requests moved to another commit or
	// closed during the evaluation, so the verdict was not posted.
	Superseded bool
	// Warnings are what else went wrong: why the evidence was not stored, which
	// also fails the verdict, and the parts of the advice on the pull request
	// that failed, which the check stands without.
	Warnings []string
}

// commitID matches a full SHA-1 or SHA-256 commit ID. Anything else could name
// a branch, which can move between the lookup and the evaluation.
var commitID = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

// Run evaluates the pull requests whose head is req.HeadSHA and writes the
// verdict to w. Pull requests that target other branches are ignored, because a
// check belongs to the commit: one earned against another branch would still
// count after a retarget (ADR 0029). A stacked pull request targets the base of
// its stack and is rated on its own changes (ADR 0038).
//
// With req.Publish it also posts the verdict as a check run, before writing it.
// The token for that is fetched before the evaluation, so a run that can't post
// fails early, and is revoked at the end. When the default branch moves during
// the evaluation, Run evaluates again, so that an outdated policy doesn't
// decide. Outside shadow mode it then shows the verdict on the pull requests
// too.
//
// With req.Evidence it stores a record of the verdict before posting it. When
// that fails, the verdict becomes a failure (ADR 0009). A superseded verdict is
// neither posted nor stored.
//
// An error means the verdict was not written or not posted, so the caller must
// not report success.
func Run(ctx context.Context, w io.Writer, req Request) (Result, error) {
	if !commitID.MatchString(req.HeadSHA) {
		return Result{}, fmt.Errorf("head %q is not a full commit ID", req.HeadSHA)
	}
	var records sink.Sink
	if req.Evidence != nil {
		if req.Publish == nil {
			return Result{}, errors.New("evidence is only stored for a verdict that is posted")
		}
		var err error
		if records, err = req.Evidence.open(req); err != nil {
			return Result{}, err
		}
	}
	repo, client, err := reader(req)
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
	var post *github.Client
	if req.Publish != nil {
		if post, err = publisher(ctx, req); err != nil {
			return res, err
		}
		// The token expires within the hour anyway, so a verdict that was
		// posted doesn't fail because the token could not be ended sooner.
		defer func() { _ = post.RevokeToken(context.WithoutCancel(ctx)) }()
	}
	if post == nil {
		res.Verdict = evaluate(ctx, req, base.SHA, parent(pulls))
	} else {
		res.Verdict, pulls, res.Superseded = settle(ctx, client, repo, req, base, pulls)
		if !res.Superseded {
			if records != nil {
				if err := store(ctx, records, req, pulls, res.Verdict); err != nil {
					res.Verdict = failed(errNotStored, res.Verdict.Inputs)
					res.Warnings = append(res.Warnings, fmt.Sprintf("evidence: %v", err))
				}
			}
			check := req.Publish.check(req.HeadSHA, res.Verdict)
			app, err := post.PostCheck(ctx, repo, check)
			if err != nil {
				return res, err
			}
			res.Posted = string(check.Conclusion)
			if req.Publish.Mode != Shadow {
				res.Warnings = append(res.Warnings, advise(ctx, post, repo, app, pulls, res.Verdict)...)
			}
		}
	}
	if err := report.Write(w, req.Format, res.Verdict); err != nil {
		return res, fmt.Errorf("write verdict: %w", err)
	}
	return res, nil
}

// settle evaluates req's change until the verdict is still current when it is
// done, and returns it with the pull requests as they are then. An evaluation
// takes a while. If the default branch moved meanwhile, its policy may be
// another one, and the run that push started may already have posted the newer
// verdict, so an older one must not replace it. superseded is true when no pull
// request is left to post to. When GitHub can't be asked again, or nothing
// holds still for maxEvaluations, the verdict is a failure.
func settle(ctx context.Context, client *github.Client, repo github.Repo, req Request, base github.Branch, pulls []github.PullRequest) (v verdict.Verdict, now []github.PullRequest, superseded bool) {
	for range maxEvaluations {
		v = evaluate(ctx, req, base.SHA, parent(pulls))
		tip, err := client.DefaultBranch(ctx, repo)
		if err == nil {
			now, err = client.OpenPulls(ctx, repo, tip.Name, req.HeadSHA)
		}
		if err != nil {
			// Post the failure, so an earlier passing check doesn't stand.
			return failed(err, v.Inputs), nil, false
		}
		if len(now) == 0 {
			return v, nil, true
		}
		if tip == base && parent(now) == parent(pulls) {
			return v, now, false
		}
		base, pulls = tip, now
	}
	err := fmt.Errorf("the default branch or the pull request below moved during all %d evaluations", maxEvaluations)
	return failed(err, v.Inputs), now, false
}

// reader returns req's repository and the client the gate reads it with.
func reader(req Request) (github.Repo, *github.Client, error) {
	repo, err := github.ParseRepo(req.Repository)
	if err != nil {
		return github.Repo{}, nil, err
	}
	client, err := github.New(github.Options{
		Token: github.TokenFromEnv(req.Getenv), MaxWait: maxWait, Transport: req.Transport,
	})
	return repo, client, err
}

// parent returns the head below pulls in their stack, or empty for none. They
// all have the same head commit and share its check, so when they would be
// measured from different places it returns none, which measures from the
// default branch.
func parent(pulls []github.PullRequest) string {
	for _, p := range pulls {
		if p.Parent != pulls[0].Parent {
			return ""
		}
	}
	return pulls[0].Parent
}

// evaluate rates req's change against tip, downloading the commits first when
// req asks for that. parent is the head below it in a stack, or empty. Like the
// engine, it always returns a verdict: a failed download fails closed.
func evaluate(ctx context.Context, req Request, tip, parent string) verdict.Verdict {
	change, cleanup, err := prepare(ctx, req, tip, parent)
	if err != nil {
		return failed(err, verdict.Inputs{ToolVersion: req.ToolVersion, Base: tip, Head: req.HeadSHA})
	}
	defer cleanup()
	return engine.Evaluate(ctx, change)
}

// prepare returns the engine request for req's change, as evaluation describes
// it, once its commits are there to read: with req.Fetch it downloads them into
// a temporary repository. The caller runs cleanup when it is done with them.
func prepare(ctx context.Context, req Request, tip, parent string) (change engine.Request, cleanup func(), err error) {
	if !req.Fetch {
		return evaluation(req, tip, parent), func() {}, nil
	}
	dir, err := os.MkdirTemp("", "priskinator-")
	if err != nil {
		return engine.Request{}, nil, fmt.Errorf("fetch the commits: %w", err)
	}
	cleanup = func() { _ = os.RemoveAll(dir) }
	download := req.download
	if download == nil {
		download = fetch.Commits
	}
	url := "https://" + Host + "/" + req.Repository + ".git"
	commits := []string{tip, req.HeadSHA}
	if parent != "" {
		commits = append(commits, parent)
	}
	if err := download(ctx, dir, url, github.TokenFromEnv(req.Getenv), commits...); err != nil {
		cleanup()
		return engine.Request{}, nil, fmt.Errorf("fetch the commits: %w", err)
	}
	req.Dir = dir
	return evaluation(req, tip, parent), cleanup, nil
}

// failed is the verdict when err stopped an evaluation of inputs.
func failed(err error, inputs verdict.Inputs) verdict.Verdict {
	v := verdict.Failed(err)
	v.Inputs = inputs
	return v
}

// evaluation is the engine request for req's change against tip, the default
// branch's current commit. Every pull request Run finds has the same head and
// target, so one evaluation serves them all. The base is the branch's tip, not
// the commit recorded on the pull request, which can be older and hold an older
// policy. For a stacked pull request the change is measured from parent, the
// head below it (ADR 0038).
func evaluation(req Request, tip, parent string) engine.Request {
	return engine.Request{
		Repo: req.Dir, Base: tip, Parent: parent, Head: req.HeadSHA, FromMergeBase: true,
		OrgPolicyPath: req.OrgPolicyPath, AstGrep: req.AstGrep, Gitleaks: req.Gitleaks, ToolVersion: req.ToolVersion,
	}
}
