package fetch

import (
	"encoding/pem"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/zendern/priskinator/internal/testgit"
)

// recorder keeps the Authorization headers a server saw.
type recorder struct {
	mu   sync.Mutex
	seen []string
}

func (r *recorder) add(h string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seen = append(r.seen, h)
}

// take returns the headers since the last call.
func (r *recorder) take() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	seen := r.seen
	r.seen = nil
	return seen
}

// serve publishes r over https with git's own server, at /o/r.git, and lets git
// trust its certificate. It returns the address and what records its requests.
func serve(t *testing.T, r *testgit.Repo) (string, *recorder) {
	t.Helper()
	execPath, err := exec.Command("git", "--exec-path").Output()
	if err != nil {
		t.Fatal(err)
	}
	backend := &cgi.Handler{
		Path: filepath.Join(strings.TrimSpace(string(execPath)), "git-http-backend"),
		Root: "/o/r.git",
		Env:  []string{"GIT_PROJECT_ROOT=" + filepath.Join(r.Dir, ".git"), "GIT_HTTP_EXPORT_ALL=1"},
	}
	auth := &recorder{}
	mux := http.NewServeMux()
	mux.HandleFunc("/o/r.git/", func(w http.ResponseWriter, req *http.Request) {
		auth.add(req.Header.Get("Authorization"))
		backend.ServeHTTP(w, req)
	})
	mux.HandleFunc("/moved.git/", func(w http.ResponseWriter, req *http.Request) {
		http.Redirect(w, req, strings.Replace(req.URL.String(), "/moved.git", "/o/r.git", 1), http.StatusMovedPermanently)
	})
	s := httptest.NewTLSServer(mux)
	t.Cleanup(s.Close)

	ca := filepath.Join(t.TempDir(), "ca.pem")
	block := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: s.Certificate().Raw})
	if err := os.WriteFile(ca, block, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_SSL_CAINFO", ca)
	t.Setenv("NO_PROXY", "127.0.0.1")
	t.Setenv("no_proxy", "127.0.0.1")
	return s.URL, auth
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestCommits(t *testing.T) {
	r := testgit.New(t)
	r.Write("a.txt", "one\n")
	base := r.Commit("base")
	r.Git("checkout", "-q", "-b", "fork")
	r.Write("a.txt", "two\n")
	head := r.Commit("head")
	// The head of a closed or fork pull request is on no branch.
	r.Git("checkout", "-q", "main")
	r.Git("update-ref", "refs/pull/7/head", head)
	r.Git("branch", "-D", "fork")
	r.Git("tag", "v1")
	url, auth := serve(t, r)

	dir := t.TempDir()
	if err := Commits(t.Context(), dir, url+"/o/r.git", "s3cret", base, head); err != nil {
		t.Fatal(err)
	}
	if got := git(t, dir, "show", head+":a.txt"); got != "two" {
		t.Errorf("a.txt at the head = %q, want two", got)
	}
	if got := git(t, dir, "merge-base", base, head); got != base {
		t.Errorf("merge base = %s, want %s", got, base)
	}
	if got := git(t, dir, "rev-parse", "--is-shallow-repository", "--is-bare-repository"); got != "false\ntrue" {
		t.Errorf("shallow, bare = %q, want a full bare repository", got)
	}
	if got := git(t, dir, "for-each-ref"); got != "" {
		t.Errorf("refs = %q, want none", got)
	}
	for _, name := range []string{"hooks", "FETCH_HEAD"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			t.Errorf("%s exists", name)
		}
	}
	// "x-access-token:s3cret"
	if seen := auth.take(); len(seen) == 0 || slices.ContainsFunc(seen, func(h string) bool { return h != "Basic eC1hY2Nlc3MtdG9rZW46czNjcmV0" }) {
		t.Errorf("Authorization = %q, want the token on every request", seen)
	}
	config, err := os.ReadFile(filepath.Join(dir, "config"))
	if err != nil || strings.Contains(string(config), "Authorization") {
		t.Errorf("config = %s, %v, want no credential stored", config, err)
	}
}

func TestCommitsWithoutAToken(t *testing.T) {
	r := testgit.New(t)
	head := r.Commit("head")
	url, auth := serve(t, r)
	if err := Commits(t.Context(), t.TempDir(), url+"/o/r.git", "", head); err != nil {
		t.Fatal(err)
	}
	if seen := auth.take(); len(seen) == 0 || slices.ContainsFunc(seen, func(h string) bool { return h != "" }) {
		t.Errorf("Authorization = %q, want requests without one", seen)
	}
}

// The caller's git settings could redirect the download or run a program.
func TestCommitsIgnoresTheCallersGitSettings(t *testing.T) {
	r := testgit.New(t)
	head := r.Commit("head")
	url, _ := serve(t, r)
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url.https://127.0.0.1:1/.insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", url)
	t.Setenv("GIT_DIR", t.TempDir())
	if err := Commits(t.Context(), t.TempDir(), url+"/o/r.git", "", head); err != nil {
		t.Error(err)
	}
}

func TestCommitsErrors(t *testing.T) {
	r := testgit.New(t)
	head := r.Commit("head")
	url, auth := serve(t, r)
	missing := strings.Repeat("a", 40)
	for name, tc := range map[string]struct {
		url     string
		commits []string
		want    string
	}{
		"plain http":     {strings.Replace(url, "https", "http", 1) + "/o/r.git", []string{head}, "want an https address"},
		"a file":         {"file://" + r.Dir, []string{head}, "want an https address"},
		"no commits":     {url + "/o/r.git", nil, "no commits to fetch"},
		"a branch":       {url + "/o/r.git", []string{head, "main"}, `"main": not a full commit ID`},
		"a flag":         {url + "/o/r.git", []string{"--upload-pack=x"}, "not a full commit ID"},
		"missing commit": {url + "/o/r.git", []string{head, missing}, "git fetch: exit status"},
		"a redirect":     {url + "/moved.git", []string{head}, "git fetch: exit status"},
	} {
		t.Run(name, func(t *testing.T) {
			auth.take()
			err := Commits(t.Context(), t.TempDir(), tc.url, "s3cret", tc.commits...)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
			if strings.Contains(err.Error(), "s3cret") || strings.Contains(err.Error(), "eC1hY2Nlc3M") {
				t.Errorf("error = %v holds the token", err)
			}
			if name == "a redirect" && len(auth.take()) != 0 {
				t.Error("the token followed the redirect")
			}
		})
	}
	err := Commits(t.Context(), filepath.Join(t.TempDir(), "gone"), url+"/o/r.git", "", head)
	if err == nil || !strings.Contains(err.Error(), "git init") {
		t.Errorf("missing directory: error = %v, want git init's", err)
	}
}
