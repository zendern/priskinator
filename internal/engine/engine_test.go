package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/zendern/priskinator/internal/changeset"
	"github.com/zendern/priskinator/internal/policy"
	"github.com/zendern/priskinator/internal/scoring"
	"github.com/zendern/priskinator/internal/testgit"
	"github.com/zendern/priskinator/internal/verdict"
)

func writeFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "org.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestEvaluateFailsClosed(t *testing.T) {
	r := testgit.New(t)
	r.Write("a.txt", "a\n")
	base := r.Commit("base")
	r.Write("a.txt", "b\n")
	head := r.Commit("head")

	bigOrg := writeFile(t, strings.Repeat("#", policy.MaxPolicyBytes+1))

	tests := []struct {
		name string
		req  Request
		want string
	}{
		{"bad base", Request{Repo: r.Dir, Base: "nope", Head: head}, "resolve nope"},
		{"bad head", Request{Repo: r.Dir, Base: base, Head: "nope"}, "resolve nope"},
		{"missing git", Request{Repo: r.Dir, Base: base, Head: head, Git: filepath.Join(t.TempDir(), "git")}, ""},
		{"missing org", Request{Repo: r.Dir, Base: base, Head: head, OrgPolicyPath: filepath.Join(t.TempDir(), "nope.yaml")}, "org baseline"},
		{"org is a directory", Request{Repo: r.Dir, Base: base, Head: head, OrgPolicyPath: t.TempDir()}, "org baseline"},
		{"oversize org", Request{Repo: r.Dir, Base: base, Head: head, OrgPolicyPath: bigOrg}, "over the policy size limit"},
		{"invalid org", Request{Repo: r.Dir, Base: base, Head: head, OrgPolicyPath: writeFile(t, "version: 99\n")}, "unsupported policy version 99"},
		{"diff fails", Request{Repo: r.Dir, Base: base, Head: head, Git: fakeGit(t, "--raw")}, "list changes"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := evaluate(context.Background(), tt.req, &known{}); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestEvaluateRejectsNonRegularFiles(t *testing.T) {
	for _, tc := range []struct {
		name string
		path string
		head bool
	}{
		{"base policy", PolicyPath, false},
		{"base attributes", AttributesPath, false},
		{"head policy", PolicyPath, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := testgit.New(t)
			r.Write("target", "version: 1\n")
			if err := os.MkdirAll(filepath.Join(r.Dir, ".priskinator"), 0o755); err != nil {
				t.Fatal(err)
			}
			if !tc.head {
				r.Symlink(filepath.Join("..", "target"), tc.path)
			}
			base := r.Commit("base")
			if tc.head {
				r.Symlink(filepath.Join("..", "target"), tc.path)
			}
			r.Write("a.txt", "a\n")
			head := r.Commit("head")
			_, err := evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: head}, &known{})
			if err == nil || !strings.Contains(err.Error(), "not a regular file") {
				t.Errorf("error = %v, want a not-regular error", err)
			}
		})
	}
}

func TestHeadChanges(t *testing.T) {
	loose := []byte("version: 1\nlimits:\n  max_changed_lines: 9000\n")
	tight := []byte("version: 1\nlimits:\n  max_changed_lines: 4000\n")
	file := func(b []byte) policyFile { return policyFile{data: b, exists: true} }
	none := policyFile{}
	tightEff, err := policy.Resolve(nil, tight)
	if err != nil {
		t.Fatal(err)
	}
	defaults := &policy.Result{Policy: policy.Defaults()}

	hp, got := headChanges(noGuard, nil, defaults, none, file(loose))
	if len(got) != 1 || got[0].Path != "/limits/max_changed_lines" || hp.Deleted || hp.Err != nil || hp.Path != PolicyPath {
		t.Errorf("new loosening = %+v, %+v", hp, got)
	}
	if hp, got := headChanges(noGuard, nil, defaults, file(loose), file(loose)); got != nil || hp.Deleted || hp.Err != nil {
		t.Errorf("unchanged policy = %+v, %+v; want nothing", hp, got)
	}
	if hp, got := headChanges(noGuard, nil, defaults, none, none); got != nil || hp.Deleted {
		t.Errorf("no policy on either side = %+v, %+v; want nothing", hp, got)
	}

	hp, got = headChanges(noGuard, nil, tightEff, file(tight), none)
	if !hp.Deleted || hp.Err != nil || len(got) != 1 || got[0].Message != "raises 4000 to 5000" {
		t.Errorf("deleted tight policy = %+v, %+v; want the lost limit", hp, got)
	}
	// Deleting the policy proposes nothing of its own, so what the guard
	// refuses without it, such as a .gitattributes mark, is not a loosening.
	refuse := func(r *policy.Result) scoring.Generated {
		r.Refuse(AttributesPath, "refused")
		return noGuard(r)
	}
	if hp, got := headChanges(refuse, nil, tightEff, file(tight), none); !hp.Deleted || len(got) != 1 || got[0].Path == AttributesPath {
		t.Errorf("deleted policy with a refused mark = %+v, %+v; want only the lost limit", hp, got)
	}
	hp, got = headChanges(noGuard, nil, defaults, file(loose), none)
	if !hp.Deleted || len(got) != 0 {
		t.Errorf("deleted loose policy = %+v, %+v; want deleted and nothing lost", hp, got)
	}

	for name, data := range map[string][]byte{"invalid": []byte("version: 99\n"), "empty file": {}} {
		hp, got = headChanges(noGuard, nil, tightEff, file(tight), file(data))
		if hp.Err == nil || hp.Deleted || len(got) != 1 || got[0].Message != "raises 4000 to 5000" {
			t.Errorf("%s head policy = %+v, %+v; want its error and the lost limit", name, hp, got)
		}
	}
	// An empty file is not the same as no file.
	if hp, _ := headChanges(noGuard, nil, defaults, none, file([]byte{})); hp.Err == nil {
		t.Errorf("empty head policy over none = %+v; want its error", hp)
	}

	if hp, got := headChanges(noGuard, []byte("version: 99\n"), defaults, none, file(loose)); hp.Err == nil || got != nil {
		t.Errorf("invalid org baseline = %+v, %+v; want it reported as an invalid head policy", hp, got)
	}
}

// An edit is compared with the base's own policy as well as the defaults, and
// each loosened field is called out once.
func TestHeadChangesCallsOutLoosenedRepoRules(t *testing.T) {
	const org = "version: 1\ntriggers:\n  G1.ci-workflows:\n    risk: high\n"
	limit := func(n int) string { return fmt.Sprintf("version: 1\nlimits:\n  max_changed_lines: %d\n", n) }
	for name, tc := range map[string]struct {
		base, head string
		want       []string
	}{
		"still tighter than the defaults": {limit(4000), limit(4500), []string{"/limits/max_changed_lines raises 4000 to 4500"}},
		"past the defaults too":           {limit(4000), limit(9000), []string{"/limits/max_changed_lines raises 4000 to 9000"}},
		"loosens a loosening further":     {limit(6000), limit(9000), []string{"/limits/max_changed_lines raises 6000 to 9000"}},
		// As before this comparison: the head still loosens the default.
		"tightens a loosening": {limit(9000), limit(8000), []string{"/limits/max_changed_lines raises 5000 to 8000"}},
		"tightens":             {limit(4500), limit(4000), nil},
		"loosening in force, another field": {
			limit(9000), limit(9000) + "  max_changed_files: 100\n", nil,
		},
		// Both the base and the head score below the default, so the message
		// matches the loosening already in force. It must still be called out.
		"lowers points again": {
			"version: 1\nscoring:\n  factors:\n    size:\n      - {points: 20}\n",
			"version: 1\nscoring:\n  factors:\n    size:\n      - {points: 10}\n",
			[]string{"/scoring/factors/size gives some values fewer points than the baseline"},
		},
		"an org rule": {
			"version: 1\n", "version: 1\ntriggers:\n  G1.ci-workflows:\n    risk: low\n",
			[]string{"/triggers/G1.ci-workflows/risk lowers the risk floor from high to low"},
		},
		"refused and loosened at one path": {
			"version: 1\n", "version: 1\nscoring:\n  exclude_paths: [\"**\", \"docs/**\"]\n",
			[]string{
				"/scoring/exclude_paths refuses **: it names no directory, file name or extension, so it matches every path",
				"/scoring/exclude_paths excludes paths the baseline scores: docs/**",
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			baseRes, err := policy.Resolve([]byte(org), []byte(tc.base))
			if err != nil || baseRes.ConfigErr != nil {
				t.Fatalf("Resolve: %v, %v", err, baseRes.ConfigErr)
			}
			hp, ws := headChanges(noGuard, []byte(org), baseRes, policyFile{[]byte(tc.base), true}, policyFile{[]byte(tc.head), true})
			if hp.Deleted || hp.Err != nil {
				t.Fatalf("head policy = %+v, want an edit", hp)
			}
			var got []string
			for _, w := range ws {
				got = append(got, w.Path+" "+w.Message)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("proposed\n%q\nwant\n%q", got, tc.want)
			}
		})
	}
}

// Issue #162's example: the repo raises its own limit and stays under the
// default.
func TestEvaluateCallsOutALoosenedRepoRule(t *testing.T) {
	r := testgit.New(t)
	r.Write(PolicyPath, "version: 1\nlimits:\n  max_changed_lines: 4000\n")
	base := r.Commit("base")
	r.Write(PolicyPath, "version: 1\nlimits:\n  max_changed_lines: 4500\n")
	head := r.Commit("raise")

	v := Evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: head})
	want := []verdict.Reason{{Rule: verdict.TriggerPolicyLoosening, File: "/limits/max_changed_lines", Detail: "raises 4000 to 4500"}}
	if got := policyReasons(v); !slices.Equal(got, want) || !slices.Contains(v.Triggers, verdict.TriggerPolicyLoosening) {
		t.Errorf("triggered %v, reasons %+v; want %+v", v.Triggers, got, want)
	}
}

func TestEvaluateHeadPolicyChanges(t *testing.T) {
	r := testgit.New(t)
	r.Write(PolicyPath, "version: 1\ntriggers:\n  repo.payments:\n    paths: [\"payments/**\"]\n    risk: high\n")
	base := r.Commit("base")
	r.Git("rm", "-q", PolicyPath)
	deleted := r.Commit("delete")
	r.Git("checkout", "-q", base)
	r.Write(PolicyPath, "version: 1\nbogus: true\n")
	broken := r.Commit("break")

	v := Evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: deleted})
	if !slices.Contains(v.Reasons, verdict.Reason{Rule: verdict.TriggerPolicyLoosening, File: "/triggers/repo.payments", Detail: "removes the rule"}) {
		t.Errorf("deleted policy: reasons %+v, want the removed rule", v.Reasons)
	}
	v = Evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: broken})
	if len(v.Reasons) == 0 || !slices.ContainsFunc(v.Reasons, func(r verdict.Reason) bool {
		return r.File == PolicyPath && strings.Contains(r.Detail, "makes the repo policy invalid") && strings.Contains(r.Detail, "bogus")
	}) {
		t.Errorf("invalid policy: reasons %+v, want its config error", v.Reasons)
	}
}

// fakeGit returns a git wrapper that fails any call whose arguments include match.
func fakeGit(t *testing.T, match string) string {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(t.TempDir(), "git")
	body := "#!/bin/sh\ncase \" $* \" in *\" " + match + " \"*) echo injected failure >&2; exit 1;; esac\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return script
}

func TestEvaluateReturnsTheVerdict(t *testing.T) {
	r := testgit.New(t)
	r.Write("README.md", "# readme\n")
	base := r.Commit("base")
	r.Write("README.md", "# readme\n\nMore words.\n")
	head := r.Commit("head")

	v := Evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: head, ToolVersion: "v1.2.3"})
	if v.EvaluationFailed() || v.Score == nil || v.Error != "" {
		t.Errorf("Evaluate = %+v, want a computed verdict", v)
	}
	want, err := policyHash(policy.Defaults())
	if err != nil {
		t.Fatal(err)
	}
	cs, err := changeset.FromGit(context.Background(), r.Dir, base, head, changeset.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if got := v.Inputs; got != (verdict.Inputs{ToolVersion: "v1.2.3", Base: base, Head: head, PolicySHA256: want, DiffSHA256: cs.DiffSHA256}) {
		t.Errorf("Inputs = %+v, want the tool version, both commits, the diff's hash and the defaults' hash %s", got, want)
	}
	if again := Evaluate(context.Background(), Request{Repo: r.Dir, Base: "HEAD~1", Head: "HEAD", ToolVersion: "v1.2.3"}); !reflect.DeepEqual(again, v) {
		t.Errorf("same change by other revision names = %+v, want %+v", again, v)
	}
}

// TestEvaluateRecordsKnownInputsOnFailure checks that a failed verdict still
// names what was known when evaluation stopped.
func TestEvaluateRecordsKnownInputsOnFailure(t *testing.T) {
	r := testgit.New(t)
	base := r.Commit("base")
	r.Write(".priskinator/policy.yaml", "version: 1\n")
	head := r.Commit("head")
	badOrg := writeFile(t, "version: 99\n")
	cs, err := changeset.FromGit(context.Background(), r.Dir, base, head, changeset.Options{})
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		req  Request
		want verdict.Inputs
	}{
		{"bad base", Request{Base: "nope", Head: head}, verdict.Inputs{ToolVersion: "t"}},
		{"bad head", Request{Base: base, Head: "nope"}, verdict.Inputs{ToolVersion: "t", Base: base}},
		{"bad org baseline", Request{Base: base, Head: head, OrgPolicyPath: badOrg}, verdict.Inputs{ToolVersion: "t", Base: base, Head: head, OrgPolicySHA256: fileHash([]byte("version: 99\n"), true), DiffSHA256: cs.DiffSHA256}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.req.Repo, tt.req.ToolVersion = r.Dir, "t"
			v := Evaluate(context.Background(), tt.req)
			if !v.EvaluationFailed() || v.Inputs != tt.want {
				t.Errorf("Evaluate = %+v, want a failed verdict with inputs %+v", v, tt.want)
			}
		})
	}
}

func TestEvaluateHashesTheEffectivePolicy(t *testing.T) {
	r := testgit.New(t)
	r.Write(".priskinator/policy.yaml", "version: 1\nlimits:\n  max_changed_files: 7\n")
	base := r.Commit("base")
	head := r.Commit("head")
	v := Evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: head})
	defaults, err := policyHash(policy.Defaults())
	if err != nil {
		t.Fatal(err)
	}
	if v.EvaluationFailed() || len(v.Inputs.PolicySHA256) != 64 || v.Inputs.PolicySHA256 == defaults {
		t.Errorf("PolicySHA256 = %q, want a hash that differs from the defaults' %s", v.Inputs.PolicySHA256, defaults)
	}
}

func TestPolicyHash(t *testing.T) {
	a, err := policyHash(policy.Defaults())
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := policyHash(policy.Defaults()); a != b {
		t.Errorf("hash changed between calls: %s, %s", a, b)
	}
	data, err := yaml.Marshal(policy.Defaults())
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	if want := hex.EncodeToString(sum[:]); a != want {
		t.Errorf("policyHash = %s, want the SHA-256 of the YAML encoding, %s", a, want)
	}

	boom := errors.New("boom")
	orig := marshalPolicy
	t.Cleanup(func() { marshalPolicy = orig })
	marshalPolicy = func(*policy.Policy) ([]byte, error) { return nil, boom }
	if got, err := policyHash(policy.Defaults()); !errors.Is(err, boom) || got != "" || !strings.Contains(err.Error(), "hash effective policy") {
		t.Errorf("policyHash with a failing encoder = %q, %v", got, err)
	}

	r := testgit.New(t)
	base := r.Commit("base")
	if v := Evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: base}); !v.EvaluationFailed() || !strings.Contains(v.Error, "boom") {
		t.Errorf("Evaluate with a failing encoder = %+v, want it failed closed", v)
	}
}

func TestEvaluateFailsClosedAsAVerdict(t *testing.T) {
	r := testgit.New(t)
	head := r.Commit("head")

	v := Evaluate(context.Background(), Request{Repo: r.Dir, Base: "nope", Head: head})
	if !v.EvaluationFailed() || v.Risk != policy.RiskHigh || v.HumanReview != verdict.HumanReviewRequired || !strings.Contains(v.Error, "resolve nope") {
		t.Errorf("Evaluate = %+v, want an evaluation-error verdict naming the bad revision", v)
	}
}

func TestReadOrgPolicy(t *testing.T) {
	if data, err := readOrgPolicy(""); data != nil || err != nil {
		t.Errorf("no org baseline = %q, %v; want nil, nil", data, err)
	}
	path := writeFile(t, "version: 1\n")
	if data, err := readOrgPolicy(path); string(data) != "version: 1\n" || err != nil {
		t.Errorf("org baseline = %q, %v", data, err)
	}
	exact := writeFile(t, strings.Repeat("#", policy.MaxPolicyBytes))
	if data, err := readOrgPolicy(exact); len(data) != policy.MaxPolicyBytes || err != nil {
		t.Errorf("org baseline at the limit = %d bytes, %v", len(data), err)
	}
	big := writeFile(t, strings.Repeat("#", policy.MaxPolicyBytes+1))
	if _, err := readOrgPolicy(big); !errors.Is(err, errOversizePolicy) {
		t.Errorf("oversize org baseline = %v, want errOversizePolicy", err)
	}
}

// TestEvaluateHashesThePolicyFiles checks that two evaluations with the same
// effective policy but different layers record different inputs: which layer
// set a value decides whether a loosening is applied or refused.
func TestEvaluateHashesThePolicyFiles(t *testing.T) {
	r := testgit.New(t)
	repoPolicy := "version: 1\nlimits:\n  max_changed_lines: 9000\n"
	r.Write(PolicyPath, repoPolicy)
	base := r.Commit("base")
	head := r.Commit("head")
	orgPolicy := "version: 1\nlimits:\n  max_changed_lines: 9000\n"
	org := writeFile(t, orgPolicy)

	alone := Evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: head})
	withOrg := Evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: head, OrgPolicyPath: org})
	if alone.EvaluationFailed() || withOrg.EvaluationFailed() {
		t.Fatalf("evaluations failed: %+v, %+v", alone, withOrg)
	}
	if alone.Inputs.PolicySHA256 != withOrg.Inputs.PolicySHA256 {
		t.Fatalf("effective policies differ; the test needs them equal")
	}
	if alone.Inputs.OrgPolicySHA256 != "" || withOrg.Inputs.OrgPolicySHA256 != fileHash([]byte(orgPolicy), true) {
		t.Errorf("org hashes = %q, %q", alone.Inputs.OrgPolicySHA256, withOrg.Inputs.OrgPolicySHA256)
	}
	for _, v := range []verdict.Verdict{alone, withOrg} {
		if v.Inputs.RepoPolicySHA256 != fileHash([]byte(repoPolicy), true) {
			t.Errorf("repo hash = %q", v.Inputs.RepoPolicySHA256)
		}
	}
	if got := fileHash([]byte("x"), false); got != "" {
		t.Errorf("fileHash of no file = %q, want none", got)
	}
	if got := fileHash(nil, true); got != "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855" {
		t.Errorf("fileHash(empty file) = %q, want the empty SHA-256", got)
	}
}

// noGuard leaves a resolved policy as it is.
func noGuard(*policy.Result) scoring.Generated { return scoring.Generated{} }

func TestExplainReturnsTheEffectivePolicy(t *testing.T) {
	r := testgit.New(t)
	r.Write(PolicyPath, "version: 1\nlimits:\n  max_changed_files: 7\n")
	base := r.Commit("base")
	r.Write("a.md", "a\n")
	head := r.Commit("head")

	req := Request{Repo: r.Dir, Base: base, Head: head}
	v, p := Explain(context.Background(), req)
	if p == nil || p.Limits.MaxChangedFiles == nil || *p.Limits.MaxChangedFiles != 7 {
		t.Fatalf("policy = %+v, want the repo's limit applied", p)
	}
	if hash, err := policyHash(p); err != nil || hash != v.Inputs.PolicySHA256 {
		t.Errorf("policy hash = %s, %v; the verdict names %s", hash, err, v.Inputs.PolicySHA256)
	}
	if again := Evaluate(context.Background(), req); !reflect.DeepEqual(again, v) {
		t.Errorf("Evaluate = %+v, want Explain's verdict %+v", again, v)
	}

	req.Head = "nope"
	if v, p := Explain(context.Background(), req); !v.EvaluationFailed() || p != nil {
		t.Errorf("Explain = %+v, %+v; want a failed verdict and no policy", v, p)
	}
}
