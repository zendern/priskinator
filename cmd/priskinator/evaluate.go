package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/zendern/priskinator/internal/engine"
	"github.com/zendern/priskinator/internal/evidence"
	"github.com/zendern/priskinator/internal/report"
)

// Exit codes. A verdict is a result, whatever its risk, so evaluate exits 0
// for every evaluated change; 1 means the verdict is an evaluation error, or
// it could not be written or recorded.
const (
	exitOK    = 0
	exitError = 1
	exitUsage = 2
)

const evaluateUsage = `usage: priskinator evaluate --base <rev> --head <rev> [flags]

Evaluates the change from base to head against the base commit's policy and
prints the verdict. The base commit's .priskinator/policy.yaml and
.gitattributes apply; the head's policy is read only to call out loosenings.

With --evidence-dir, it also stores an evidence record of the evaluation, failed
ones included, under that directory. --host and --repo-name are then
required.

Flags:
`

// now is the time recorded in evidence. Tests replace it.
var now = time.Now

// runEvaluate parses the evaluate flags, evaluates the change with the engine
// and writes the verdict. The evaluation itself lives in internal/engine and
// the output formats in internal/report (ADR 0022).
func runEvaluate(args []string, stdout, stderr io.Writer) int {
	req := engine.Request{ToolVersion: version}
	var format, evidenceDir string
	var record evidence.Evaluation
	fs := flag.NewFlagSet("evaluate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, evaluateUsage)
		fs.PrintDefaults()
	}
	fs.StringVar(&req.Base, "base", "", "base revision (required)")
	fs.StringVar(&req.Head, "head", "", "head revision (required)")
	fs.StringVar(&req.Repo, "repo", ".", "path to the git repository")
	fs.StringVar(&req.OrgPolicyPath, "org-policy", "", "org baseline policy file")
	fs.StringVar(&req.AstGrep, "ast-grep", "", "ast-grep binary for the content rules (default: ast-grep on PATH)")
	fs.StringVar(&req.Gitleaks, "gitleaks", "", "gitleaks binary that looks for secrets (default: gitleaks on PATH)")
	fs.StringVar(&format, "format", string(report.Human), "output format: human, json or markdown")
	fs.StringVar(&evidenceDir, "evidence-dir", "", "existing directory to store an evidence record in")
	fs.StringVar(&record.Host, "host", "", "git host, such as github.com, recorded in evidence")
	fs.StringVar(&record.Repo, "repo-name", "", "repository path on the host, such as owner/name, recorded in evidence")
	fs.StringVar(&record.ChangeID, "change-id", "", "pull or merge request ID, recorded in evidence")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	f, ok := report.ParseFormat(format)
	if fs.NArg() > 0 || req.Base == "" || req.Head == "" || !ok || (evidenceDir != "" && (record.Host == "" || record.Repo == "")) {
		fs.Usage()
		return exitUsage
	}

	ctx := context.Background()
	record.At = now()
	v := engine.Evaluate(ctx, req)
	if err := report.Write(stdout, f, v); err != nil {
		_, _ = fmt.Fprintf(stderr, "write verdict: %v\n", err)
		return exitError
	}
	if evidenceDir != "" {
		record.Verdict = v
		if err := storeEvidence(ctx, evidence.Dir(evidenceDir), record); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return exitError
		}
	}
	if v.EvaluationFailed() {
		return exitError
	}
	return exitOK
}

// storeEvidence records e in sink.
func storeEvidence(ctx context.Context, sink evidence.Sink, e evidence.Evaluation) error {
	r, err := evidence.NewEvaluation(e)
	if err != nil {
		return err
	}
	return sink.Put(ctx, r)
}
