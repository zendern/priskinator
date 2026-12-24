package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/zendern/priskinator/internal/testgit"
)

func TestExplain(t *testing.T) {
	r := testgit.New(t)
	r.Write(".priskinator/policy.yaml", "version: 1\ntriggers:\n  repo.payments:\n    paths: [\"payments/**\"]\n    risk: high\n    reviewers: [payments]\n")
	base := r.Commit("base")
	r.Write("payments/charge.go", "package payments\n")
	head := r.Commit("head")

	stdout, stderr, code := runCLI("explain", "--repo", r.Dir, "--base", base, "--head", head)
	if code != exitOK || stderr != "" {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	golden(t, "../explain/fired.txt", stdout)

	// The printed policy is what the hash covers, so a reader can check it.
	_, rest, _ := strings.Cut(stdout, "effective policy (sha256 ")
	hash, text, _ := strings.Cut(rest, "):\n\n")
	if sum := sha256.Sum256([]byte(text)); hash != hex.EncodeToString(sum[:]) {
		t.Errorf("the printed policy does not match its hash %s", hash)
	}

	stdout, _, code = runCLI("explain", "--repo", r.Dir, "--base", "nope", "--head", head)
	if code != exitError || !strings.Contains(stdout, "evaluation-error") || !strings.Contains(stdout, "effective policy: not known") {
		t.Errorf("failed evaluation: exit %d, stdout %s", code, stdout)
	}

	var errOut bytes.Buffer
	if code := run([]string{"explain", "--repo", r.Dir, "--base", base, "--head", head}, failingWriter{}, &errOut); code != exitError || !strings.Contains(errOut.String(), "write explanation: disk full") {
		t.Errorf("failed write: exit %d, stderr %q", code, errOut.String())
	}
}

func TestExplainUsage(t *testing.T) {
	for _, args := range [][]string{
		{}, {"--base", "main"}, {"--head", "main"}, {"--base", "main", "--head", "main", "extra"}, {"--bogus"},
	} {
		stdout, stderr, code := runCLI(append([]string{"explain"}, args...)...)
		if code != exitUsage || stdout != "" || !strings.Contains(stderr, "usage: priskinator explain") {
			t.Errorf("explain %v = %d, stdout %q, stderr %q; want usage", args, code, stdout, stderr)
		}
	}
}

func TestExplainTakesTheScannerFlags(t *testing.T) {
	r := testgit.New(t)
	base := r.Commit("base")
	r.Write("a.go", "package a\n")
	head := r.Commit("head")
	for _, tool := range []string{"ast-grep", "gitleaks"} {
		stdout, _, code := runCLI("explain", "--repo", r.Dir, "--base", base, "--head", head, "--"+tool, "/nonexistent/"+tool)
		if code != exitOK || !strings.Contains(stdout, "find "+tool) {
			t.Errorf("--%s: exit %d, output %q; want the given binary looked for", tool, code, stdout)
		}
	}
}
