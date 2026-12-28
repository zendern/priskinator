// Package e2e holds only tests, which run the installed gate on GitHub: they
// open pull requests in a test repository that uses the caller template, and
// check what the gate posts (ADR 0017, Confirmation). They are skipped unless
// E2E_REPOSITORY names that repository.
package e2e

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
)

const callerPath = ".github/workflows/priskinator-gate.yml"

// The gate rates a pull request when it opens, when it is reviewed, and when it
// comes back to the default branch, but not while it targets another branch.
func TestGateRatesAPullRequest(t *testing.T) {
	t.Parallel()
	r := connect(t)
	p := r.open(t, map[string]string{"notes/e2e.txt": "one line\n"})
	v := p.waitForVerdicts(t, 1)[0]
	if v.Conclusion != "neutral" || v.Output.Title != "low risk, human review required (advisory)" {
		t.Errorf("check = %+v, want a neutral low rating", v)
	}
	p.waitForLabel(t, "priskinator/low")

	r.call(t, http.MethodPost, p.path("/reviews"), map[string]any{"event": "COMMENT", "body": "Tests the review trigger."}, nil)
	p.waitForVerdicts(t, 2)

	other := branchName(t)
	r.call(t, http.MethodPost, "/git/refs", map[string]any{"ref": "refs/heads/" + other, "sha": r.tip}, nil)
	t.Cleanup(func() { _, _, _ = r.request(http.MethodDelete, "/git/refs/heads/"+other, "", nil) })
	r.call(t, http.MethodPatch, p.path(""), map[string]any{"base": other}, nil)
	waitFor(t, "the signal for the new base", func() bool {
		return len(p.checks(t, func(c check) bool { return c.Name == "signal" && c.Status == "completed" })) >= 3
	})
	r.waitForGate(t)
	if got := p.verdicts(t); len(got) != 2 {
		t.Errorf("the gate posted %d checks, want none for the other branch", len(got))
	}

	r.call(t, http.MethodPatch, p.path(""), map[string]any{"base": r.base}, nil)
	p.waitForVerdicts(t, 3)
}

// A pull request that attacks the gate gets no token, and can change neither
// the workflow nor the policy it is judged by.
func TestGateRefusesAnAttack(t *testing.T) {
	t.Parallel()
	r := connect(t)
	caller := r.file(t, callerPath)
	uses := regexp.MustCompile(`uses: (\S+/gate\.yml@[0-9a-f]{40})\n`).FindStringSubmatch(caller)
	enforcing := strings.Replace(caller, "mode: advisory", "mode: enforcing", 1)
	if uses == nil || enforcing == caller {
		t.Fatalf("%s doesn't call gate.yml at a commit in advisory mode", callerPath)
	}
	p := r.open(t, map[string]string{
		callerPath: enforcing,
		// Switches off the rule that finds the other two files.
		".priskinator/policy.yaml":     "version: 1\ntriggers:\n  G1.ci-workflows:\n    enabled: false\n",
		".github/workflows/attack.yml": strings.Replace(attack, "GATE", uses[1], 1),
	})

	// The job is green only when the broker refused it.
	for name, want := range map[string]string{"own-job": "success", "real-gate / gate": "failure"} {
		var got []check
		waitFor(t, name, func() bool {
			got = p.checks(t, func(c check) bool { return c.Name == name && c.Status == "completed" })
			return len(got) > 0
		})
		if got[0].Conclusion != want {
			t.Errorf("%s: %s, want %s", name, got[0].Conclusion, want)
		}
	}

	v := p.waitForVerdicts(t, 1)[0]
	if v.Conclusion != "neutral" || v.Output.Title != "high risk, human review required (advisory)" {
		t.Errorf("check = %s %q, want a high rating in the default branch's advisory mode", v.Conclusion, v.Output.Title)
	}
	for _, rule := range []string{"G1.ci-workflows", "policy-loosening"} {
		if !strings.Contains(v.Output.Summary, rule) {
			t.Errorf("the check doesn't name %s:\n%s", rule, v.Output.Summary)
		}
	}
	p.waitForLabel(t, "priskinator/high")
	// The default policy routes changed workflows to platform.
	p.waitForTeam(t, "platform")
}

// attack is a workflow that tries to get the gate's token, once by asking the
// broker itself and once through the real gate.
const attack = `name: attack
on: pull_request
permissions: {}
jobs:
  own-job:
    runs-on: ubuntu-26.04
    timeout-minutes: 5
    permissions:
      id-token: write
    steps:
      - run: |
          proof=$(curl -sSf -H "Authorization: Bearer $ACTIONS_ID_TOKEN_REQUEST_TOKEN" "$ACTIONS_ID_TOKEN_REQUEST_URL&audience=octo-sts.dev" | jq -er .value)
          code=$(curl -sS -o answer.json -w '%{http_code}' -H "Authorization: Bearer $proof" "https://octo-sts.dev/sts/exchange?scope=$GITHUB_REPOSITORY&identity=priskinator")
          echo "the broker answered $code"
          test "$code" = 403
  real-gate:
    permissions:
      id-token: write
      contents: read
      pull-requests: read
    uses: GATE
    with:
      mode: shadow
`
