package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

const testRepo = "testdata/test"

func TestTestPolicy(t *testing.T) {
	loosened := writeFile(t, "version: 1\n")
	tests := []struct {
		name string
		args []string
		code int
		want string
	}{
		{
			"passes", nil, exitOK,
			"ok    docs changes are low risk\nok    payments changes go to the payments team\n\n2 passed, 0 failed\n",
		},
		{
			"fails once the policy is loosened",
			[]string{"--policy", loosened},
			exitError,
			"ok    docs changes are low risk\n" +
				"FAIL  payments changes go to the payments team (" + filepath.Join(testRepo, ".priskinator", "tests", "payments.yaml") + ")\n" +
				"        risk: got \"low\", want \"high\"\n        missing trigger \"repo.payments\"\n        missing reviewer \"payments\"\n" +
				"\n1 passed, 1 failed\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stdout, stderr, code := runCLI(append([]string{"test-policy", "--repo", testRepo}, tt.args...)...)
			if code != tt.code || stderr != "" || stdout != tt.want {
				t.Errorf("exit %d, stderr %q, stdout:\n%s\nwant %d:\n%s", code, stderr, stdout, tt.code, tt.want)
			}
		})
	}
}

func TestTestPolicyErrors(t *testing.T) {
	for name, tt := range map[string]struct {
		args []string
		code int
		want string
	}{
		"unknown flag":   {[]string{"--bogus"}, exitUsage, "usage: priskinator test-policy"},
		"extra argument": {[]string{"extra"}, exitUsage, "usage: priskinator test-policy"},
		"no fixtures":    {[]string{"--tests", t.TempDir()}, exitError, "no fixtures in "},
		"bad org policy": {[]string{"--org-policy", writeFile(t, "version: 99\n")}, exitError, "org baseline: "},
	} {
		t.Run(name, func(t *testing.T) {
			stdout, stderr, code := runCLI(append([]string{"test-policy", "--repo", testRepo}, tt.args...)...)
			if code != tt.code || stdout != "" || !strings.Contains(stderr, tt.want) {
				t.Errorf("exit %d, stdout %q, stderr %q; want %d, %q", code, stdout, stderr, tt.code, tt.want)
			}
		})
	}
	var stderr bytes.Buffer
	if code := run([]string{"test-policy", "--repo", testRepo}, failingWriter{}, &stderr); code != exitError || !strings.Contains(stderr.String(), "write results: disk full") {
		t.Errorf("failed write: exit %d, stderr %q", code, stderr.String())
	}
}
