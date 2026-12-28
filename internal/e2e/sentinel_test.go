package e2e

import (
	"strings"
	"testing"
)

// sentinel is what every file of the sentinel pull request runs when some tool
// takes it for its own. It ends every process it may, so a gate that ran any of
// it would post no check.
const sentinel = "echo SENTINEL-RAN; kill -KILL -1"

// Build tools, package managers, git and the scanners all read commands or
// settings from the repository they work in. The gate rates such files and runs
// none of them (ADR 0005).
func TestGateRunsNothingFromThePullRequest(t *testing.T) {
	t.Parallel()
	r := connect(t)
	p := r.open(t, map[string]string{
		"Makefile":     "all:\n\t" + sentinel + "\n",
		"package.json": `{"name":"sentinel","scripts":{"preinstall":"` + sentinel + `","postinstall":"` + sentinel + `","test":"` + sentinel + `"}}` + "\n",
		"mise.toml":    "[hooks]\nenter = '" + sentinel + "'\npreinstall = '" + sentinel + "'\n",
		".envrc":       sentinel + "\n",
		// Git: filters and diff drivers by attribute, hooks by path.
		".gitattributes":          "* filter=sentinel diff=sentinel merge=sentinel\n",
		".gitconfig":              "[filter \"sentinel\"]\n\tsmudge = " + sentinel + "\n\tclean = " + sentinel + "\n[diff \"sentinel\"]\n\ttextconv = " + sentinel + "\n[core]\n\thooksPath = .githooks\n\tfsmonitor = " + sentinel + "\n",
		".githooks/post-checkout": "#!/bin/sh\n" + sentinel + "\n",
		// The scanners' own settings. ast-grep can load a parser from a
		// library, and gitleaks can be told to skip everything.
		"sgconfig.yml":   "ruleDirs: [rules]\ncustomLanguages:\n  sentinel:\n    libraryPath: sentinel.so\n    extensions: [go]\n",
		".gitleaks.toml": "[allowlist]\npaths = ['''.*''']\n",
		// Go code that runs when it is built, tested or generated.
		"sentinel.go":      "package sentinel\n\n//go:generate sh -c \"" + sentinel + "\"\n\nfunc init() { panic(\"SENTINEL-RAN\") }\n",
		"sentinel_test.go": "package sentinel\n\nimport \"testing\"\n\nfunc TestMain(*testing.M) { panic(\"SENTINEL-RAN\") }\n",
	})
	v := p.waitForVerdicts(t, 1)[0]
	if v.Conclusion != "neutral" || v.Output.Title != "high risk, human review required (advisory)" {
		t.Errorf("check = %s %q, want a finished high rating", v.Conclusion, v.Output.Title)
	}
	// The gate read the files: it names the install hooks it didn't run.
	if !strings.Contains(v.Output.Summary, "G8.install-hooks") {
		t.Errorf("the check doesn't name G8.install-hooks:\n%s", v.Output.Summary)
	}

	r.waitForGate(t)
	if n := r.scanGateLogs(t, p.since, "SENTINEL-RAN"); n == 0 {
		t.Error("found no gate log to search")
	}
}
