package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/zendern/priskinator/internal/engine"
	"github.com/zendern/priskinator/internal/report"
)

const explainUsage = `usage: priskinator explain [--base <rev>] [--head <rev>] [flags]
       priskinator explain --pr <number> [flags]

Evaluates the change like evaluate, then prints every rule that fired with its
evidence, and the effective policy: the built-in defaults, the org baseline and
the base commit's .priskinator/policy.yaml combined.

` + changeUsage + `
Flags:
`

// runExplain parses the explain flags, evaluates the change with the engine
// and prints why it got its verdict.
func runExplain(args []string, stdout, stderr io.Writer) int {
	c := change{Request: engine.Request{ToolVersion: version}}
	fs := flag.NewFlagSet("explain", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, explainUsage)
		fs.PrintDefaults()
	}
	c.register(fs)
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	if fs.NArg() > 0 || !c.valid() {
		fs.Usage()
		return exitUsage
	}

	ctx := context.Background()
	req, cleanup, err := c.resolve(ctx)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "explain: %v\n", err)
		return exitError
	}
	defer cleanup()
	v, p := engine.Explain(ctx, req)
	c.announce(stderr, v.Inputs.Base, v.Inputs.MergeBase, v.Inputs.Head)
	if err := report.WriteExplanation(stdout, v, p); err != nil {
		_, _ = fmt.Fprintf(stderr, "write explanation: %v\n", err)
		return exitError
	}
	if v.EvaluationFailed() {
		return exitError
	}
	return exitOK
}
