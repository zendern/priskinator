package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/zendern/priskinator/internal/engine"
	"github.com/zendern/priskinator/internal/report"
)

const explainUsage = `usage: priskinator explain --base <rev> --head <rev> [flags]

Evaluates the change like evaluate, then prints every rule that fired with its
evidence, and the effective policy: the built-in defaults, the org baseline and
the base commit's .priskinator/policy.yaml combined.

Flags:
`

// runExplain parses the explain flags, evaluates the change with the engine
// and prints why it got its verdict.
func runExplain(args []string, stdout, stderr io.Writer) int {
	req := engine.Request{ToolVersion: version}
	fs := flag.NewFlagSet("explain", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, explainUsage)
		fs.PrintDefaults()
	}
	fs.StringVar(&req.Base, "base", "", "base revision (required)")
	fs.StringVar(&req.Head, "head", "", "head revision (required)")
	fs.StringVar(&req.Repo, "repo", ".", "path to the git repository")
	fs.StringVar(&req.OrgPolicyPath, "org-policy", "", "org baseline policy file")
	fs.StringVar(&req.AstGrep, "ast-grep", "", "ast-grep binary for the content rules (default: ast-grep on PATH)")
	fs.StringVar(&req.Gitleaks, "gitleaks", "", "gitleaks binary that looks for secrets (default: gitleaks on PATH)")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	if fs.NArg() > 0 || req.Base == "" || req.Head == "" {
		fs.Usage()
		return exitUsage
	}

	v, p := engine.Explain(context.Background(), req)
	if err := report.WriteExplanation(stdout, v, p); err != nil {
		_, _ = fmt.Fprintf(stderr, "write explanation: %v\n", err)
		return exitError
	}
	if v.EvaluationFailed() {
		return exitError
	}
	return exitOK
}
