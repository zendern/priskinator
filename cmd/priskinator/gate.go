package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/zendern/priskinator/internal/gate"
	"github.com/zendern/priskinator/internal/report"
)

const gateUsage = `usage: priskinator gate --repository <owner/name> --head-sha <commit> [flags]

Finds the open pull requests into the repository's default branch whose head is
the commit, evaluates the change against the default branch's current policy and
prints the verdict. It reads GitHub with the token in GH_TOKEN or GITHUB_TOKEN,
and git from a full clone that has both commits. It publishes nothing yet.

Flags:
`

// runGate parses the gate flags and runs the gate. The orchestration lives in
// internal/gate (ADR 0022).
func runGate(args []string, stdout, stderr io.Writer) int {
	req := gate.Request{ToolVersion: version, Getenv: os.Getenv}
	var format string
	fs := flag.NewFlagSet("gate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, gateUsage)
		fs.PrintDefaults()
	}
	fs.StringVar(&req.Repository, "repository", "", "GitHub repository, as owner/name (required)")
	fs.StringVar(&req.HeadSHA, "head-sha", "", "full ID of the head commit to gate (required)")
	fs.StringVar(&req.Dir, "repo", ".", "path to the git repository")
	fs.StringVar(&req.OrgPolicyPath, "org-policy", "", "org baseline policy file")
	fs.StringVar(&req.AstGrep, "ast-grep", "", "ast-grep binary for the content rules (default: ast-grep on PATH)")
	fs.StringVar(&format, "format", string(report.Human), "output format: human, json or markdown")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	f, ok := report.ParseFormat(format)
	if fs.NArg() > 0 || req.Repository == "" || req.HeadSHA == "" || !ok {
		fs.Usage()
		return exitUsage
	}
	req.Format = f

	res, err := gate.Run(context.Background(), stdout, req)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "gate: %v\n", err)
		return exitError
	}
	if len(res.Pulls) == 0 {
		_, _ = fmt.Fprintf(stderr, "%s is not the head of an open pull request into the default branch; nothing to gate\n", req.HeadSHA)
		return exitOK
	}
	if res.Verdict.EvaluationFailed() {
		return exitError
	}
	return exitOK
}
