#!/usr/bin/env bash
# Runs gremlins on one target (a package directory, or . for the module) with
# the thresholds in .gremlins.yaml. It also fails when more than
# MAX_NO_VERDICT_PERCENT of the mutants timed out or had no test result:
# gremlins leaves those out of efficacy, so many of them hide results. A few are
# expected, since a mutant that turns a loop infinite can only time out. A target
# with no mutants at all passes.
#
# usage: scripts/gremlins.sh <gremlins binary> <target> [gremlins flags...]
set -euo pipefail

MAX_NO_VERDICT_PERCENT=${MAX_NO_VERDICT_PERCENT:-2}

gremlins=$1 target=$2
shift 2

report="$(mktemp)"
trap 'rm -f "$report"' EXIT

code=0
"$gremlins" unleash --output "$report" "$@" "$target" || code=$?

if [[ ! -s "$report" ]]; then
	echo "gremlins: no report for $target" >&2
	exit "$((code == 0 ? 1 : code))"
fi

# The build and the tests can each time out. ERRORED means the tests never ran,
# for example because the package didn't load.
no_verdict=$(jq '[.files[]?.mutations[]? | select(.status | IN("TIMED OUT", "RUN TIMED OUT", "ERRORED"))] | length' "$report")
all=$(jq '[.files[]?.mutations[]?] | length' "$report")
if ((no_verdict * 100 > all * MAX_NO_VERDICT_PERCENT)); then
	echo "gremlins: $no_verdict of $all mutants in $target timed out or errored (limit ${MAX_NO_VERDICT_PERCENT}%); their results are unknown." >&2
	echo "For timeouts, raise timeout-coefficient in .gremlins.yaml or speed up the tests." >&2
	exit 1
fi
exit "$code"
