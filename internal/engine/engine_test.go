package engine

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zendern/priskinator/internal/policy"
	"github.com/zendern/priskinator/internal/verdict"
)

// repo is a scratch git repository for engine tests.
type repo struct {
	t   *testing.T
	dir string
}

func newRepo(t *testing.T) *repo {
	t.Helper()
	r := &repo{t: t, dir: t.TempDir()}
	r.git("init", "-q", "-b", "main")
	r.git("commit", "-q", "--allow-empty", "-m", "root")
	return r
}

func (r *repo) git(args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", append([]string{
		"-c", "user.name=test", "-c", "user.email=test@example.com",
		"-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null",
	}, args...)...)
	cmd.Dir = r.dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r *repo) write(path, content string) {
	r.t.Helper()
	full := filepath.Join(r.dir, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r *repo) symlink(target, path string) {
	r.t.Helper()
	if err := os.Symlink(target, filepath.Join(r.dir, path)); err != nil {
		r.t.Fatal(err)
	}
}

func (r *repo) commit(msg string) string {
	r.t.Helper()
	r.git("add", "-A")
	r.git("commit", "-q", "--allow-empty", "-m", msg)
	return r.git("rev-parse", "HEAD")
}

func writeFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "org.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestEvaluateFailsClosed(t *testing.T) {
	r := newRepo(t)
	r.write("a.txt", "a\n")
	base := r.commit("base")
	r.write("a.txt", "b\n")
	head := r.commit("head")

	bigOrg := writeFile(t, strings.Repeat("#", policy.MaxPolicyBytes+1))

	tests := []struct {
		name string
		req  Request
		want string
	}{
		{"bad base", Request{Repo: r.dir, Base: "nope", Head: head}, "resolve nope"},
		{"bad head", Request{Repo: r.dir, Base: base, Head: "nope"}, "resolve nope"},
		{"missing git", Request{Repo: r.dir, Base: base, Head: head, Git: filepath.Join(t.TempDir(), "git")}, ""},
		{"missing org", Request{Repo: r.dir, Base: base, Head: head, OrgPolicyPath: filepath.Join(t.TempDir(), "nope.yaml")}, "org baseline"},
		{"org is a directory", Request{Repo: r.dir, Base: base, Head: head, OrgPolicyPath: t.TempDir()}, "org baseline"},
		{"oversize org", Request{Repo: r.dir, Base: base, Head: head, OrgPolicyPath: bigOrg}, "over the policy size limit"},
		{"invalid org", Request{Repo: r.dir, Base: base, Head: head, OrgPolicyPath: writeFile(t, "version: 99\n")}, "unsupported policy version 99"},
		{"diff fails", Request{Repo: r.dir, Base: base, Head: head, Git: fakeGit(t, "--raw")}, "list changes"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := evaluate(context.Background(), tt.req); err == nil || !strings.Contains(err.Error(), tt.want) {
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
			r := newRepo(t)
			r.write("target", "version: 1\n")
			if err := os.MkdirAll(filepath.Join(r.dir, ".priskinator"), 0o755); err != nil {
				t.Fatal(err)
			}
			if !tc.head {
				r.symlink(filepath.Join("..", "target"), tc.path)
			}
			base := r.commit("base")
			if tc.head {
				r.symlink(filepath.Join("..", "target"), tc.path)
			}
			r.write("a.txt", "a\n")
			head := r.commit("head")
			_, err := evaluate(context.Background(), Request{Repo: r.dir, Base: base, Head: head})
			if err == nil || !strings.Contains(err.Error(), "not a regular file") {
				t.Errorf("error = %v, want a not-regular error", err)
			}
		})
	}
}

func TestProposedWeakenings(t *testing.T) {
	loose := []byte("version: 1\nlimits:\n  max_changed_lines: 9000\n")
	head := func(b []byte) func() ([]byte, error) { return func() ([]byte, error) { return b, nil } }

	got, err := proposedWeakenings(nil, nil, head(loose))
	if err != nil || len(got) != 1 || got[0].Path != "/limits/max_changed_lines" {
		t.Errorf("new loosening = %+v, %v", got, err)
	}
	if got, err := proposedWeakenings(nil, loose, head(loose)); err != nil || got != nil {
		t.Errorf("unchanged policy = %+v, %v; want none", got, err)
	}
	if got, err := proposedWeakenings(nil, loose, head(nil)); err != nil || got != nil {
		t.Errorf("deleted policy = %+v, %v; want none", got, err)
	}
	if _, err := proposedWeakenings([]byte("version: 99\n"), nil, head(loose)); err == nil {
		t.Error("an invalid org baseline was accepted")
	}
	boom := errors.New("boom")
	if _, err := proposedWeakenings(nil, nil, func() ([]byte, error) { return nil, boom }); !errors.Is(err, boom) {
		t.Errorf("read error = %v, want boom", err)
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
	r := newRepo(t)
	r.write("README.md", "# readme\n")
	base := r.commit("base")
	r.write("README.md", "# readme\n\nMore words.\n")
	head := r.commit("head")

	v := Evaluate(context.Background(), Request{Repo: r.dir, Base: base, Head: head})
	if v.EvaluationFailed() || v.Score == nil || v.Error != "" {
		t.Errorf("Evaluate = %+v, want a computed verdict", v)
	}
}

func TestEvaluateFailsClosedAsAVerdict(t *testing.T) {
	r := newRepo(t)
	head := r.commit("head")

	v := Evaluate(context.Background(), Request{Repo: r.dir, Base: "nope", Head: head})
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
