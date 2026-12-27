package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"time"

	"github.com/zendern/priskinator/internal/engine"
	"github.com/zendern/priskinator/internal/evidence"
	"github.com/zendern/priskinator/internal/evidence/sink"
	"github.com/zendern/priskinator/internal/evidence/sink/file"
	"github.com/zendern/priskinator/internal/gate"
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

const evaluateUsage = `usage: priskinator evaluate [--base <rev>] [--head <rev>] [flags]
       priskinator evaluate --pr <number> [flags]

Evaluates the change from base to head against the base commit's policy and
prints the verdict. The base commit's .priskinator/policy.yaml and
.gitattributes apply; the head's policy is read only to call out loosenings.

` + changeUsage + `
With --evidence-dir, it also stores an evidence record of the evaluation, failed
ones included, under that directory. The record names the git host and the
repository, as in the clone's origin remote. With --pr it names that pull
request instead. One that can't be looked up or downloaded is an error with no
verdict, so it leaves no record. The record also says where the evaluation ran:
the CI run and runner, or just "local" outside CI.

Flags:
`

// now is the clock, for the time recorded in evidence and the period simulate
// scores. Tests replace it.
var now = time.Now

// runEvaluate parses the evaluate flags, evaluates the change with the engine
// and writes the verdict. The evaluation itself lives in internal/engine and
// the output formats in internal/report (ADR 0022).
func runEvaluate(args []string, stdout, stderr io.Writer) int {
	c := change{Request: engine.Request{ToolVersion: version}}
	var format, evidenceDir string
	var record evidence.Evaluation
	fs := flag.NewFlagSet("evaluate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, evaluateUsage)
		fs.PrintDefaults()
	}
	c.register(fs)
	fs.StringVar(&format, "format", string(report.Human), "output format: human, json or markdown")
	fs.StringVar(&evidenceDir, "evidence-dir", "", "existing directory to store an evidence record in")
	fs.StringVar(&record.ChangeID, "change-id", "", "pull or merge request ID, recorded in evidence (not with --pr, which records its own)")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	f, ok := report.ParseFormat(format)
	if fs.NArg() > 0 || !c.valid() || !ok || (c.pr != 0 && record.ChangeID != "") {
		fs.Usage()
		return exitUsage
	}

	ctx := context.Background()
	req, cleanup, err := c.resolve(ctx)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "evaluate: %v\n", err)
		return exitError
	}
	defer cleanup()
	record.At, record.Run = now(), evidence.DetectRun(os.Getenv)
	v := engine.Evaluate(ctx, req)
	c.announce(stderr, v.Inputs.Base, v.Inputs.MergeBase, v.Inputs.Head)
	if err := report.Write(stdout, f, v); err != nil {
		_, _ = fmt.Fprintf(stderr, "write verdict: %v\n", err)
		return exitError
	}
	if evidenceDir != "" {
		record.Verdict = v
		if err := storeEvidence(ctx, file.Dir(evidenceDir), c, record); err != nil {
			_, _ = fmt.Fprintf(stderr, "evaluate: %v\n", err)
			return exitError
		}
	}
	if v.EvaluationFailed() {
		return exitError
	}
	return exitOK
}

// storeEvidence records e, the evaluation of c, in s.
func storeEvidence(ctx context.Context, s sink.Sink, c change, e evidence.Evaluation) error {
	if c.pr != 0 {
		e.Host, e.Repo, e.ChangeID = gate.Host, c.repository, strconv.Itoa(c.pr)
	} else {
		origin, err := engine.Origin(ctx, c.Repo)
		if err == nil {
			e.Host, e.Repo, err = evidence.Location(origin)
		}
		if err != nil {
			return fmt.Errorf("find which repository the evidence is for: %w", err)
		}
	}
	r, err := evidence.NewEvaluation(e)
	if err != nil {
		return err
	}
	return s.Put(ctx, r)
}
