package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/zendern/priskinator/internal/engine"
	"github.com/zendern/priskinator/internal/gate"
	"github.com/zendern/priskinator/internal/report"
)

const simulateUsage = `usage: priskinator simulate [flags]

Scores the pull requests already merged to a branch, as if priskinator had
rated each one when it merged, and prints how many land at each risk level and
which triggers fire. It also marks the ones that proved risky: reverted by any
later commit, or fixed within 30 days by one that says it is a fix and changes
a line they wrote. The second is a guess. Recent pull requests have had less
time for either.
It reads a local clone and posts nothing.

A pull request is a commit on the branch that names one the way GitHub does:
"title (#123)" or "Merge pull request #123 from ...". Pull requests merged by
rebasing don't, and are counted as skipped. --github finds those too: it lists
the merged pull requests from GitHub, with the token in GH_TOKEN or GITHUB_TOKEN,
and still reads their commits from the clone. Without a token, GitHub allows few
requests an hour, and this waits for more.

The clone must have the full history and contents of the period: not a shallow
or partial one.

--since and --until take a date (2026-06-01, midnight UTC), a time
(2026-06-01T09:00:00Z), or a number of days before now (90d).

Flags:
`

// runSimulate parses the simulate flags, scores the past pull requests with
// the engine and writes the report (ADR 0032).
func runSimulate(args []string, stdout, stderr io.Writer) int {
	req := engine.SimulateRequest{ToolVersion: version}
	today := now()
	var since, until, format, repository string
	var github bool
	fs := flag.NewFlagSet("simulate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, simulateUsage)
		fs.PrintDefaults()
	}
	fs.StringVar(&req.Repo, "repo", ".", "path to the clone")
	fs.StringVar(&req.Branch, "branch", "HEAD", "branch the pull requests were merged to")
	fs.StringVar(&since, "since", "90d", "start of the period, included")
	fs.StringVar(&until, "until", "0d", "end of the period, not included")
	fs.BoolVar(&github, "github", false, "list the merged pull requests from GitHub instead of from the commit subjects")
	fs.StringVar(&repository, "repository", "", "GitHub repository of --github, as owner/name (default: the origin remote's)")
	fs.StringVar(&req.PolicyPath, "policy", "", "repo policy file to score every pull request with (default: the policy its base commit had)")
	fs.StringVar(&req.OrgPolicyPath, "org-policy", "", "org baseline policy file")
	fs.StringVar(&req.AstGrep, "ast-grep", "", "ast-grep binary for the content rules (default: ast-grep on PATH)")
	fs.StringVar(&req.Gitleaks, "gitleaks", "", "gitleaks binary that looks for secrets (default: gitleaks on PATH)")
	fs.StringVar(&format, "format", string(report.Human), "output format: human, json or csv")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	f, ok := report.ParseSimulationFormat(format)
	if fs.NArg() > 0 || !ok || (repository != "" && !github) {
		fs.Usage()
		return exitUsage
	}

	var err error
	if req.Since, err = parseWhen(since, today); err != nil {
		_, _ = fmt.Fprintf(stderr, "simulate: --since: %v\n", err)
		return exitUsage
	}
	if req.Until, err = parseWhen(until, today); err != nil {
		_, _ = fmt.Fprintf(stderr, "simulate: --until: %v\n", err)
		return exitUsage
	}

	ctx := context.Background()
	if github {
		if req.Merged, err = mergedPulls(ctx, req, repository); err != nil {
			_, _ = fmt.Fprintf(stderr, "simulate: %v\n", err)
			return exitError
		}
	}
	sim, err := engine.Simulate(ctx, req)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "simulate: %v\n", err)
		return exitError
	}
	if err := report.WriteSimulation(stdout, f, sim); err != nil {
		_, _ = fmt.Fprintf(stderr, "write simulation: %v\n", err)
		return exitError
	}
	return exitOK
}

// mergedPulls lists the pull requests merged in req's period from GitHub, in
// repository or, when that is empty, in the one the clone came from.
func mergedPulls(ctx context.Context, req engine.SimulateRequest, repository string) (*engine.MergedPulls, error) {
	if repository == "" {
		var err error
		if repository, err = originRepository(ctx, req.Repo); err != nil {
			return nil, err
		}
	}
	return gate.MergedPulls(ctx, gate.Request{Repository: repository, Getenv: os.Getenv}, req.Since, req.Until)
}

// parseWhen reads a date, a time, or a number of days before today, such as 90d.
// The --since and --until help describes all three.
func parseWhen(s string, today time.Time) (time.Time, error) {
	if days, ok := strings.CutSuffix(s, "d"); ok {
		n, err := strconv.ParseUint(days, 10, 16)
		if err != nil {
			return time.Time{}, fmt.Errorf("%q is not a number of days: %w", s, err)
		}
		return today.AddDate(0, 0, -int(n)), nil
	}
	if t, err := time.Parse(time.DateOnly, s); err == nil {
		return t, nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("%q is not a date (2026-06-01), a time (2026-06-01T09:00:00Z) or days (90d)", s)
	}
	return t, nil
}
