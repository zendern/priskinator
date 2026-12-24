package engine

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/zendern/priskinator/internal/scoring"
	"github.com/zendern/priskinator/internal/verdict"
)

const (
	paymentsPolicy  = "version: 1\ntriggers:\n  repo.payments:\n    paths: [\"payments/**\"]\n    risk: high\n    reviewers: [payments]\n"
	paymentsFixture = "name: payments\nchange:\n  files:\n    - {path: payments/a.go, added: 60}\nexpect:\n  risk: high\n  human_review: required\n  triggers: [repo.payments]\n  reviewers: [payments]\n  points: {size: 5}\n"
)

// tree writes files into a new directory and returns it.
func tree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestTestPolicySources(t *testing.T) {
	inline := "name: inline\npolicy: {version: 9}\nchange:\n  files: [{path: payments/a.go}]\nexpect:\n  triggers: [config-invalid]\n  triggers_absent: [repo.payments]\n"
	none := tree(t, map[string]string{TestsPath + "/a.yaml": paymentsFixture})
	withPolicy := tree(t, map[string]string{TestsPath + "/a.yaml": paymentsFixture, TestsPath + "/b.yaml": inline, PolicyPath: paymentsPolicy})
	file := writeFile(t, paymentsPolicy)
	off := writeFile(t, "version: 1\n")

	for name, tt := range map[string]struct {
		in   PolicyTest
		want []bool
	}{
		"no policy file":                {PolicyTest{Repo: none}, []bool{false}},
		"the repo's policy file":        {PolicyTest{Repo: withPolicy}, []bool{true, true}},
		"a named policy file":           {PolicyTest{Repo: none, PolicyPath: file}, []bool{true}},
		"a named file replaces repo's":  {PolicyTest{Repo: withPolicy, PolicyPath: off}, []bool{false, true}},
		"the org baseline":              {PolicyTest{Repo: none, OrgPolicyPath: file}, []bool{true}},
		"inline policy keeps org rules": {PolicyTest{Repo: withPolicy, OrgPolicyPath: file}, []bool{true, false}},
		"a named directory":             {PolicyTest{Repo: withPolicy, Dir: filepath.Join(none, TestsPath)}, []bool{true}},
	} {
		t.Run(name, func(t *testing.T) {
			out, err := TestPolicy(tt.in)
			if err != nil {
				t.Fatal(err)
			}
			var got []bool
			for _, o := range out {
				got = append(got, o.Passed())
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("passed = %v, want %v: %+v", got, tt.want, out)
			}
		})
	}
}

func TestTestPolicyNamesEachFixture(t *testing.T) {
	dir := tree(t, map[string]string{TestsPath + "/a.yaml": paymentsFixture})
	out, err := TestPolicy(PolicyTest{Repo: dir})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{`risk: got "low", want "high"`, `missing trigger "repo.payments"`, `missing reviewer "payments"`}
	if len(out) != 1 || out[0].Name != "payments" || out[0].Path != filepath.Join(dir, TestsPath, "a.yaml") || !slices.Equal(out[0].Problems, want) {
		t.Errorf("outcomes = %+v, want payments with %q", out, want)
	}
}

// TestTestPolicyUsesContentFindings checks that a finding given in a fixture
// fires its rule.
func TestTestPolicyUsesContentFindings(t *testing.T) {
	dir := tree(t, map[string]string{TestsPath + "/a.yaml": "name: x\nchange:\n  files: [{path: a.go, added: 1}]\ncontent:\n  covered: [G9.suppressions]\n  findings:\n    - {rule: G9.suppressions, path: a.go, line: 1, detail: nolint}\nexpect:\n  triggers: [G9.suppressions]\n"})
	out, err := TestPolicy(PolicyTest{Repo: dir})
	if err != nil || len(out) != 1 || !out[0].Passed() {
		t.Errorf("TestPolicy = %+v, %v; want G9.suppressions fired", out, err)
	}
}

func TestTestPolicyErrors(t *testing.T) {
	good := tree(t, map[string]string{TestsPath + "/a.yaml": paymentsFixture})
	empty := tree(t, map[string]string{TestsPath + "/README.md": "no fixtures"})
	bad := writeFile(t, "version: 99\n")
	for name, tt := range map[string]struct {
		in   PolicyTest
		want string
	}{
		"missing org baseline":  {PolicyTest{Repo: good, OrgPolicyPath: filepath.Join(good, "nope")}, "org baseline: "},
		"invalid org baseline":  {PolicyTest{Repo: good, OrgPolicyPath: bad}, "unsupported policy version 99"},
		"missing named policy":  {PolicyTest{Repo: good, PolicyPath: filepath.Join(good, "nope")}, "repo policy: "},
		"unreadable policy":     {PolicyTest{Repo: tree(t, map[string]string{PolicyPath + "/x": ""})}, "repo policy: "},
		"invalid repo policy":   {PolicyTest{Repo: good, PolicyPath: bad}, "repo policy: "},
		"no fixture directory":  {PolicyTest{Repo: t.TempDir()}, "read fixture dir"},
		"no fixtures":           {PolicyTest{Repo: empty}, "no fixtures in " + empty},
		"fixture does not load": {PolicyTest{Repo: tree(t, map[string]string{TestsPath + "/a.yaml": "nam: x\n"})}, "a.yaml"},
	} {
		t.Run(name, func(t *testing.T) {
			out, err := TestPolicy(tt.in)
			if err == nil || !strings.Contains(err.Error(), tt.want) || out != nil {
				t.Errorf("TestPolicy = %+v, %v; want %q", out, err, tt.want)
			}
		})
	}
}

func TestFixtureResultPoints(t *testing.T) {
	got := fixtureResult(verdict.Verdict{Score: &scoring.Result{Factors: []scoring.Factor{
		{Name: "size", Measured: true, Points: 5}, {Name: "complexity_delta"},
	}}})
	if len(got.Points) != 1 || got.Points["size"] != 5 {
		t.Errorf("Points = %v, want only the measured factor", got.Points)
	}
	if got := fixtureResult(verdict.Failed(errors.New("x"))); len(got.Points) != 0 || got.Risk != "high" {
		t.Errorf("failed verdict = %+v", got)
	}
}
