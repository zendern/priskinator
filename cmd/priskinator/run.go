package main

import (
	"fmt"
	"io"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

const usage = `usage: priskinator <command>

Commands:
  evaluate     Rate a change
  explain      Show why a change got its rating
  gate         Rate a pull request from CI
  simulate     Score past pull requests from a local clone
  test-policy  Check the policy against example changes
  version      Print the version

Exit codes:
  0  the command ran; a verdict was computed, whatever its risk; for
     test-policy, every fixture passed; for gate, there may be no pull request
     to evaluate
  1  evaluation failed, and any verdict printed is an evaluation error; a
     fixture failed or could not run; for simulate, nothing could be scored;
     or the verdict or its evidence could not be written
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
	case "explain":
		return runExplain(args[1:], stdout, stderr)
	case "gate":
		return runGate(args[1:], stdout, stderr)
	case "simulate":
		return runSimulate(args[1:], stdout, stderr)
	case "test-policy":
		return runTestPolicy(args[1:], stdout, stderr)
	case "version":
		_, _ = fmt.Fprintf(stdout, "priskinator %s\n", version)
		return 0
	default:
		_, _ = fmt.Fprintf(stderr, "unknown command %q\n\n%s", args[0], usage)
		return 2
	}
}
