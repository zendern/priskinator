package main

import (
	"fmt"
	"io"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

const usage = `usage: priskinator <command>

Commands:
  evaluate  Evaluate a change and print its verdict
  gate      Evaluate the pull request a commit belongs to, on GitHub
  simulate  Score past pull requests from a local clone
  version   Print the priskinator version

Exit codes:
  0  the command ran; for evaluate and gate, a verdict was computed,
     whatever its risk, or gate found no pull request to evaluate
  1  evaluation failed, and any verdict printed is an evaluation error;
     for simulate, nothing could be scored
  2  usage error
`

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, usage)
		return 2
	}

	switch args[0] {
	case "evaluate":
		return runEvaluate(args[1:], stdout, stderr)
	case "gate":
		return runGate(args[1:], stdout, stderr)
	case "simulate":
		return runSimulate(args[1:], stdout, stderr)
	case "version":
		_, _ = fmt.Fprintf(stdout, "priskinator %s\n", version)
		return 0
	default:
		_, _ = fmt.Fprintf(stderr, "unknown command %q\n\n%s", args[0], usage)
		return 2
	}
}
