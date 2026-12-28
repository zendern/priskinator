package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/zendern/priskinator/internal/gate"
	"github.com/zendern/priskinator/internal/report"
)

const gateUsage = `usage: priskinator gate --repository <owner/name> --pr <number> [flags]
       priskinator gate --repository <owner/name> --head-sha <commit> [flags]
       priskinator gate --github-event [flags]

Finds the open pull requests that target the repository's default branch, on
their own or through a stack, and whose head is the commit. It evaluates the
change against the default branch's current policy and prints the verdict. --pr
takes the commit from that pull request, as it is on GitHub now. It reads GitHub with the token in GH_TOKEN or GITHUB_TOKEN,
and git from a full clone that has both commits, or with --fetch from commits
it downloads itself.

With --github-event it runs as a GitHub Actions step: the repository comes from
the job, and the commits from the event that started it. That is the commit a
workflow_run event is for, the pull request a "/priskinator rerun" or
"/priskinator evaluate" comment from someone with write access is on, or every
open pull request after a push to the default branch.

With --mode shadow, advisory or enforcing it also posts the verdict as a check run, with a token it gets from
the token broker for the job's GitHub OIDC token. The advisory and enforcing
modes also label the pull request with its risk, request reviews from the teams
the verdict names, and keep one comment with it. With --evidence-bucket it stores
a record of the verdict first, and the check fails when it can't. Set these flags in the caller
workflow on the default branch, never from the pull request.

Flags:
`

// printMode is the --mode that posts nothing. An empty --mode is an error, so a
// caller with a missing setting notices.
const printMode = "print"

// runGate parses the gate flags and runs the gate. The orchestration lives in
// internal/gate (ADR 0022).
func runGate(args []string, stdout, stderr io.Writer) int {
	req := gate.Request{ToolVersion: version, Getenv: os.Getenv}
	var pub gate.Publish
	var ev gate.Evidence
	var format, mode string
	var fromEvent bool
	var pr int
	fs := flag.NewFlagSet("gate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, gateUsage)
		fs.PrintDefaults()
	}
	fs.StringVar(&req.Repository, "repository", "", "GitHub repository, as owner/name")
	fs.IntVar(&pr, "pr", 0, "number of the pull request to gate, instead of --head-sha")
	fs.StringVar(&req.HeadSHA, "head-sha", "", "full ID of the head commit to gate")
	fs.BoolVar(&fromEvent, "github-event", false, "take the repository and commits from the GitHub Actions event instead of --repository and --pr or --head-sha")
	fs.StringVar(&req.Dir, "repo", ".", "path to the git repository")
	fs.BoolVar(&req.Fetch, "fetch", false, "download both commits from GitHub into a temporary repository instead of reading --repo")
	fs.StringVar(&req.OrgPolicyPath, "org-policy", "", "org baseline policy file")
	fs.StringVar(&req.AstGrep, "ast-grep", "", "ast-grep binary for the content rules (default: ast-grep on PATH)")
	fs.StringVar(&req.Gitleaks, "gitleaks", "", "gitleaks binary that looks for secrets (default: gitleaks on PATH)")
	fs.StringVar(&mode, "mode", printMode, "what to do with the verdict: print it and post nothing, or also post a check run as shadow, advisory or enforcing")
	fs.StringVar(&pub.CheckName, "check-name", "priskinator", "name of the check run")
	fs.StringVar(&pub.Broker.Provider, "token-provider", "octo-sts", "where the token for the check run comes from")
	fs.StringVar(&pub.Broker.URL, "broker-url", "", "token broker address (default: https://octo-sts.dev)")
	fs.StringVar(&pub.Broker.Audience, "broker-audience", "", "audience the broker expects (default: the broker's host)")
	fs.StringVar(&pub.Broker.Identity, "broker-identity", "", "trust policy name in .github/chainguard, without .sts.yaml (default: priskinator)")
	fs.StringVar(&ev.Bucket, "evidence-bucket", "", "S3 bucket with object lock to store a record of each posted verdict in (default: none)")
	fs.StringVar(&ev.Region, "evidence-region", "", "region of the evidence bucket")
	fs.StringVar(&ev.Role, "evidence-role", "", "ARN of the role that writes to the evidence bucket")
	fs.StringVar(&ev.Endpoint, "evidence-endpoint", "", "address of an S3-compatible store (default: AWS)")
	fs.StringVar(&ev.STSEndpoint, "evidence-sts-endpoint", "", "address that exchanges the job's token for the role (default: the store's)")
	fs.StringVar(&ev.Audience, "evidence-audience", "", "audience the role expects in the job's token (default: sts.amazonaws.com)")
	fs.IntVar(&ev.RetentionDays, "evidence-retention-days", 0, "days a record can't be deleted (default: 397, which covers 13 months)")
	fs.StringVar(&format, "format", string(report.Human), "output format: human, json or markdown")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	f, ok := report.ParseFormat(format)
	named := req.Repository != "" || req.HeadSHA != "" || pr != 0
	complete := req.Repository != "" && pr >= 0 && (pr > 0) != (req.HeadSHA != "")
	if fs.NArg() > 0 || !ok || fromEvent == named || named != complete {
		fs.Usage()
		return exitUsage
	}
	req.Format = f
	if mode != printMode {
		if pub.Mode, ok = gate.ParseMode(mode); !ok || pub.CheckName == "" {
			fs.Usage()
			return exitUsage
		}
		req.Publish = &pub
	}

	if ev != (gate.Evidence{}) {
		// Half a configuration must not look like evidence is being kept.
		if req.Publish == nil || ev.Bucket == "" {
			fs.Usage()
			return exitUsage
		}
		req.Evidence = &ev
	}

	ctx := context.Background()
	if pr > 0 {
		head, err := gate.PullHead(ctx, req, pr)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "gate: %v\n", err)
			return exitError
		}
		req.HeadSHA = head
	}
	heads := []string{req.HeadSHA}
	if fromEvent {
		req.Repository = os.Getenv("GITHUB_REPOSITORY")
		payload, err := os.ReadFile(os.Getenv("GITHUB_EVENT_PATH")) //nolint:gosec // G703: the Actions runner sets the path
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "gate: read the event: %v\n", err)
			return exitError
		}
		var note string
		heads, note, err = gate.Heads(ctx, req, gate.Event{Name: os.Getenv("GITHUB_EVENT_NAME"), Payload: payload})
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "gate: %v\n", err)
			return exitError
		}
		if len(heads) == 0 {
			_, _ = fmt.Fprintf(stderr, "nothing to gate: %s\n", note)
		}
	}
	// One commit's failure doesn't keep the others from being gated.
	code := exitOK
	for _, head := range heads {
		req.HeadSHA = head
		if gateHead(ctx, req, stdout, stderr) != exitOK {
			code = exitError
		}
	}
	return code
}

// gateHead runs the gate for one commit and returns its exit code.
func gateHead(ctx context.Context, req gate.Request, stdout, stderr io.Writer) int {
	var verdict bytes.Buffer
	res, err := gate.Run(ctx, &verdict, req)
	// Name the pull requests first: one job can print many verdicts.
	for _, n := range res.Pulls {
		_, _ = fmt.Fprintf(stderr, "%s#%d at %s\n", req.Repository, n, req.HeadSHA)
	}
	_, writeErr := verdict.WriteTo(stdout)
	err = errors.Join(err, writeErr)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "gate: %v\n", err)
		return exitError
	}
	if len(res.Pulls) == 0 {
		_, _ = fmt.Fprintf(stderr, "%s is not the head of an open pull request into the default branch; nothing to gate\n", req.HeadSHA)
		return exitOK
	}
	if res.Superseded {
		_, _ = fmt.Fprintf(stderr, "%s is no longer the head of an open pull request; posted nothing\n", req.HeadSHA)
	}
	if res.Posted != "" {
		_, _ = fmt.Fprintf(stderr, "posted check %q: %s\n", req.Publish.CheckName, res.Posted)
	}
	for _, w := range res.Warnings {
		_, _ = fmt.Fprintf(stderr, "warning: %s\n", w)
	}
	if res.Verdict.EvaluationFailed() {
		return exitError
	}
	return exitOK
}
