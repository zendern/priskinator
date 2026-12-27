package main

import (
	"flag"
	"fmt"
	"io"

	"github.com/zendern/priskinator/internal/engine"
	"github.com/zendern/priskinator/internal/report"
)

const testPolicyUsage = `usage: priskinator test-policy [flags]

Checks the policy in the working tree against the fixtures in
.priskinator/tests. Each fixture is a YAML file with a made-up change and the
risk, triggers and reviewers it should get. A fixture with its own policy key
uses that in place of the repo's policy file.

Flags:
`

// runTestPolicy parses the test-policy flags, runs the fixtures with the engine and prints
// how each did.
func runTestPolicy(args []string, stdout, stderr io.Writer) int {
	var t engine.PolicyTest
	fs := flag.NewFlagSet("test-policy", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, testPolicyUsage)
		fs.PrintDefaults()
	}
	fs.StringVar(&t.Repo, "repo", ".", "path to the repository")
	fs.StringVar(&t.Dir, "tests", "", "fixture directory (default <repo>/"+engine.TestsPath+")")
	fs.StringVar(&t.PolicyPath, "policy", "", "repo policy file (default <repo>/"+engine.PolicyPath+", if it exists)")
	fs.StringVar(&t.OrgPolicyPath, "org-policy", "", "org baseline policy file")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	if fs.NArg() > 0 {
		fs.Usage()
		return exitUsage
	}

	outcomes, err := engine.TestPolicy(t)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitError
	}
	if err := report.WriteOutcomes(stdout, outcomes); err != nil {
		_, _ = fmt.Fprintf(stderr, "write results: %v\n", err)
		return exitError
	}
	for _, o := range outcomes {
		if !o.Passed() {
			return exitError
		}
	}
	return exitOK
}
