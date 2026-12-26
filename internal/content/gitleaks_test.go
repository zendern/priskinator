package content

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// Fake secrets, in pieces so this repository's own secret scan stays quiet.
const (
	fakeToken  = "ghp_" + "aB3dE5fG7hJ9kL1mN3pQ5rS7tU9vW1xY3zA5"
	otherToken = "ghp_" + "Zz9yX8wV7uT6sR5qP4oN3mL2kJ1iH0gF9eD8"
)

func tokenLine(token string) string { return `token = "` + token + "\"\n" }

// noBase is a base that has none of the files.
func noBase(string) (File, bool, error) { return File{}, false, nil }

// baseFiles is a base holding the given files at the same paths.
func baseFiles(files map[string]string) func(string) (File, bool, error) {
	return func(path string) (File, bool, error) {
		c, ok := files[path]
		return File{Path: path, Content: []byte(c)}, ok, nil
	}
}

// settings loads a config from files, as the engine does from the base commit.
func settings(t *testing.T, files map[string]string) GitleaksConfig {
	t.Helper()
	c, err := LoadGitleaksConfig(readFrom(files))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func readFrom(files map[string]string) func(string) ([]byte, bool, error) {
	return func(path string) ([]byte, bool, error) {
		c, ok := files[path]
		return []byte(c), ok, nil
	}
}

type at struct {
	path string
	line int
}

// secretsAt scans files with the pinned gitleaks, which must be on PATH, and
// returns where it found secrets.
func secretsAt(t *testing.T, files []File, c GitleaksConfig, base func(string) (File, bool, error)) []at {
	t.Helper()
	found, err := ScanSecrets(context.Background(), files, c, base, Options{})
	if err != nil {
		t.Fatalf("these tests need gitleaks %s on PATH (mise install): %v", GitleaksVersion, err)
	}
	var out []at
	for _, f := range found {
		if f.Trigger != SecretsTrigger {
			t.Errorf("trigger = %q", f.Trigger)
		}
		if strings.Contains(f.Message+f.Rule+f.Path, "ghp_") {
			t.Errorf("finding %+v holds the secret", f)
		}
		out = append(out, at{f.Path, f.Line})
	}
	return out
}

func wantAt(t *testing.T, got []at, want ...at) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("secrets at %v, want %v", got, want)
	}
}

func TestScanSecretsKeepsOnlyAddedLines(t *testing.T) {
	t.Parallel()
	src := tokenLine(fakeToken) + "\n" + tokenLine(otherToken)
	found, err := ScanSecrets(context.Background(), []File{
		{Path: "b.txt", Content: []byte(src), Added: []int{2, 3}},
		{Path: "a/b.go", Content: []byte(src), Added: []int{1}},
		{Path: "none.txt", Content: []byte(src), Added: []int{2}},
	}, GitleaksConfig{}, noBase, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for i := range found {
		if found[i].Message == "" {
			t.Errorf("no message in %+v", found[i])
		}
		found[i].Message = ""
	}
	want := []Finding{
		{Trigger: SecretsTrigger, Rule: "github-pat", Path: "a/b.go", Line: 1},
		{Trigger: SecretsTrigger, Rule: "github-pat", Path: "b.txt", Line: 3},
	}
	if !reflect.DeepEqual(found, want) {
		t.Errorf("ScanSecrets = %+v, want %+v", found, want)
	}
}

func TestScanSecretsReportsAMultiLineSecretAtItsFirstAddedLine(t *testing.T) {
	t.Parallel()
	key := "-----BEGIN RSA PRIVATE " + "KEY-----\n" + strings.Repeat("MIIEpAIBAAKCAQEA3Tz2mr7SZiAMfQyuvBjM9Oi\n", 4) + "-----END RSA PRIVATE " + "KEY-----\n"
	file := func(lines ...int) []File {
		return []File{{Path: "k.txt", Content: []byte("x\n" + key + "y\n"), Added: lines}}
	}
	wantAt(t, secretsAt(t, file(4, 5), GitleaksConfig{}, noBase), at{"k.txt", 4})
	wantAt(t, secretsAt(t, file(7, 8), GitleaksConfig{}, noBase), at{"k.txt", 7})
	wantAt(t, secretsAt(t, file(1, 8), GitleaksConfig{}, noBase))
}

// Nothing in the change may hide its own secret.
func TestAChangeCannotSilenceTheScan(t *testing.T) {
	t.Parallel()
	allowAll := "[[allowlists]]\npaths = ['.*']\n"
	secret := []byte(tokenLine(fakeToken))
	files := []File{
		{Path: ".gitleaks.toml", Content: []byte(allowAll), Added: []int{1, 2}},
		{Path: ".gitleaksignore", Content: []byte("a.txt:github-pat:1\n" + tokenLine(fakeToken)), Added: []int{1, 2}},
		{Path: "a.txt", Content: secret, Added: []int{1}},
		{Path: "allow.txt", Content: []byte("t = '" + fakeToken + "' # gitleaks:allow\n"), Added: []int{1}},
		// gitleaks takes these for a PDF, brotli and an archive.
		{Path: "doc.txt", Content: append([]byte("%PDF\n"), secret...), Added: []int{1, 2}},
		{Path: "feature.branch.ts", Content: secret, Added: []int{1}},
		{Path: "feature_branch.ts", Content: secret, Added: []int{1}},
		{Path: "x.ZIP", Content: secret, Added: []int{1}},
	}
	wantAt(t, secretsAt(t, files, GitleaksConfig{}, noBase),
		at{".gitleaksignore", 2}, at{"a.txt", 1}, at{"allow.txt", 1}, at{"doc.txt", 2},
		at{"feature.branch.ts", 1}, at{"feature_branch.ts", 1}, at{"x.ZIP", 1})
}

func TestTheRepositorysOwnConfigApplies(t *testing.T) {
	t.Parallel()
	files := []File{
		{Path: "docs/a.branch.md", Content: []byte(tokenLine(fakeToken)), Added: []int{1}},
		{Path: "src/a.md", Content: []byte(tokenLine(fakeToken)), Added: []int{1}},
	}
	allowDocs := "[[allowlists]]\npaths = ['''^docs/.*\\.md$''']\n"
	useDefault := "[extend]\nuseDefault = true\n"
	for name, repo := range map[string]map[string]string{
		"allowlist": {".gitleaks.toml": useDefault + allowDocs},
		// The extended file is read from the base too, not the head's copy.
		"extended":       {".gitleaks.toml": "[Extend]\nPath = './ci/x.toml'\n", "ci/x.toml": useDefault + allowDocs},
		"extended twice": {".gitleaks.toml": "[extend]\npath = 'x.toml'\n", "x.toml": "[extend]\npath = 'y.toml'\n" + allowDocs, "y.toml": "[[rules]]\nid = 'r'\nregex = 'ghp_[A-Za-z0-9]{36}'\n[extend]\npath = 'ignored-by-gitleaks.toml'\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wantAt(t, secretsAt(t, files, settings(t, repo), noBase), at{"src/a.md", 1})
		})
	}
}

func TestARuleOnThePathAloneFiresAtTheFirstAddedLine(t *testing.T) {
	t.Parallel()
	c := settings(t, map[string]string{".gitleaks.toml": "[[rules]]\nid = 'env'\npath = '''\\.env$'''\n", ".gitleaksignore": "old.env:env:0\n"})
	files := []File{
		{Path: "a.env", Content: []byte("a\nb\nc\n"), Added: []int{2, 3}},
		{Path: "old.env", Content: []byte("a\nb\n"), Added: []int{2}},
	}
	wantAt(t, secretsAt(t, files, c, baseFiles(map[string]string{"a.env": "a\n", "old.env": "a\n"})), at{"a.env", 2})
}

// A secret the base accepted stays accepted when its line moves or changes,
// but the same line can't take a new secret.
func TestSecretsTheBaseAccepted(t *testing.T) {
	t.Parallel()
	allowed := func(token string) string { return "t = '" + token + "' # gitleaks:allow\n" }
	cases := []struct {
		name   string
		ignore string // a .gitleaksignore entry, with FILE for the file's path
		base   string
		head   string
		want   bool
	}{
		{"allow comment moved", "", allowed(fakeToken), allowed(fakeToken), false},
		{"allow comment, new secret", "", allowed(fakeToken), allowed(otherToken), true},
		{"allow comment below", "", tokenLine(fakeToken) + "x # gitleaks:allow\n", allowed(fakeToken), true},
		{"allow comment above", "", "x # gitleaks:allow\n" + tokenLine(fakeToken), allowed(fakeToken), true},
		{"no allow comment", "", tokenLine(fakeToken), allowed(fakeToken), true},
		{"ignored", "FILE:github-pat:1", tokenLine(fakeToken), tokenLine(fakeToken), false},
		{"ignored, windows line end", "FILE:github-pat:1\r", tokenLine(fakeToken), tokenLine(fakeToken), false},
		{"ignored, new secret", "FILE:github-pat:2", "\n" + tokenLine(fakeToken), tokenLine(otherToken), true},
		{"ignored on another line", "FILE:github-pat:2", tokenLine(fakeToken), tokenLine(fakeToken), true},
		{"ignored for another rule", "FILE:other:1", tokenLine(fakeToken), tokenLine(fakeToken), true},
		{"ignored in one commit", "abc:FILE:github-pat:1", tokenLine(fakeToken), tokenLine(fakeToken), true},
	}
	// One scan for every case, each in a file of its own.
	base := map[string]string{}
	ignore := "# comment\n"
	var files []File
	for i, tc := range cases {
		path := string(rune('a'+i)) + ".txt"
		base[path] = tc.base
		ignore += strings.ReplaceAll(tc.ignore, "FILE", path) + "\n"
		files = append(files, File{Path: path, Content: []byte("\n" + tc.head), Added: []int{1, 2}})
	}
	got := secretsAt(t, files, settings(t, map[string]string{".gitleaksignore": ignore}), baseFiles(base))
	for i, tc := range cases {
		if found := slices.Contains(got, at{files[i].Path, 2}); found != tc.want {
			t.Errorf("%s: found = %v, want %v", tc.name, found, tc.want)
		}
	}
}

// A rename and a copy of an accepted file both take its acceptance along; an
// unrelated new file doesn't.
func TestAcceptedSecretsFollowRenamesAndCopies(t *testing.T) {
	t.Parallel()
	src := "t = '" + fakeToken + "' # gitleaks:allow\n"
	base := func(path string) (File, bool, error) {
		return File{Path: "old.txt", Content: []byte(src)}, path != "new.txt", nil
	}
	var files []File
	for _, p := range []string{"copy.txt", "moved.txt", "new.txt"} {
		files = append(files, File{Path: p, Content: []byte(src + src), Added: []int{1, 2}})
	}
	wantAt(t, secretsAt(t, files, GitleaksConfig{}, base), at{"new.txt", 1}, at{"new.txt", 2})
}

func TestParseIgnore(t *testing.T) {
	got := parseIgnore([]byte("\n# a:b:c\n a\\b.go:rule:3 \nabc:a.go:rule:3\nshort:1\nlast:r:1"))
	if want := []string{"a/b.go:rule:3", "last:r:1"}; !slices.Equal(got, want) {
		t.Errorf("parseIgnore = %q, want %q", got, want)
	}
}

func TestDisguise(t *testing.T) {
	in := []string{
		".gitleaksignore", "sub/.gitleaksignore", ".gitleaksignore2", "a.gz/b.go", "a.tar.GZ", "gz", "x.branch.ts", "x_branch.ts", "_x_branch.ts", "y.br", "Y.Br",
	}
	want := []string{
		"_gitleaksignore", "sub/.gitleaksignore", ".gitleaksignore2", "a.gz/b.go", "a_tar_GZ", "gz", "__x_branch.ts", "x_branch.ts", "_x_branch.ts", "y_br", "Y_Br",
	}
	var files []File
	for _, p := range in {
		files = append(files, File{Path: p, Content: []byte("c")})
	}
	copies, realPath := disguise(files)
	for i, c := range copies {
		if c.Path != want[i] || realPath[c.Path] != in[i] || string(c.Content) != "\nc" {
			t.Errorf("%s: copied to %s (from %s) with %q, want %s", in[i], c.Path, realPath[c.Path], c.Content, want[i])
		}
	}
	// Two names that become the same one stay apart.
	copies, _ = disguise([]File{{Path: "a.br_gz"}, {Path: "a_br.gz"}, {Path: "a.br.gz"}})
	if copies[0].Path != "a_br_gz" || copies[1].Path != "_a_br_gz" || copies[2].Path != "__a_br_gz" {
		t.Errorf("copies = %+v", copies)
	}
}

// Only a non-empty path under extend names another file.
func TestLoadGitleaksConfigExtendsNothingElse(t *testing.T) {
	for _, config := range []string{
		"title = 't'\n[other]\npath = 'z.toml'\n",
		"[extend]\npath = ''\n",
		"[extend]\nurl = 'z.toml'\n",
	} {
		c := settings(t, map[string]string{".gitleaks.toml": config})
		if len(c.configs) != 1 || string(c.configs[0]) != config {
			t.Errorf("%q loaded as %q", config, c.configs)
		}
	}
}

func TestLoadGitleaksConfigErrors(t *testing.T) {
	boom := errors.New("boom")
	failing := func(files map[string]string, bad string) func(string) ([]byte, bool, error) {
		return func(path string) ([]byte, bool, error) {
			if path == bad {
				return nil, false, boom
			}
			return readFrom(files)(path)
		}
	}
	extends := map[string]string{".gitleaks.toml": "[extend]\npath = 'x.toml'\n"}
	for name, tc := range map[string]struct {
		read func(string) ([]byte, bool, error)
		want string
	}{
		"config unreadable":   {failing(nil, ".gitleaks.toml"), "boom"},
		"ignore unreadable":   {failing(nil, ".gitleaksignore"), "boom"},
		"extended unreadable": {failing(extends, "x.toml"), "boom"},
		"extended missing":    {readFrom(extends), "it extends x.toml, which is not in the base commit"},
		"not toml":            {readFrom(map[string]string{".gitleaks.toml": "[["}), "read gitleaks config: "},
	} {
		c, err := LoadGitleaksConfig(tc.read)
		if err == nil || !strings.Contains(err.Error(), tc.want) || !reflect.DeepEqual(c, GitleaksConfig{}) {
			t.Errorf("%s: %+v, %v; want an error with %q", name, c, err, tc.want)
		}
	}
}

func TestScanSecretsRunsNothingWithoutFiles(t *testing.T) {
	got, err := ScanSecrets(context.Background(), nil, GitleaksConfig{}, noBase, Options{Binary: "/nonexistent"})
	if got != nil || err != nil {
		t.Errorf("ScanSecrets = %v, %v", got, err)
	}
}

// fakeGitleaks stands in for gitleaks: it answers version, and runs scan for
// anything else.
func fakeGitleaks(t *testing.T, version, scan string) string {
	t.Helper()
	return writeScript(t, "#!/bin/sh\nif [ \"$1\" = version ]; then\n  echo '"+version+"'\n  exit 0\nfi\n"+scan+"\n")
}

func TestScanSecretsFailsClosed(t *testing.T) {
	report := func(file string) string {
		return `echo '[{"RuleID":"r","File":"` + file + `","Secret":"hush","StartLine":2,"EndLine":2}]'`
	}
	okBase := baseFiles(map[string]string{"a.go": "gitleaks:allow"})
	for name, tc := range map[string]struct {
		opts Options
		file File
		base func(string) (File, bool, error)
		want string
	}{
		"missing binary":  {Options{Binary: "/nonexistent/gitleaks"}, File{}, noBase, "find gitleaks"},
		"other version":   {Options{Binary: fakeGitleaks(t, "8.0.0", "")}, File{}, noBase, `reports "8.0.0", want "` + GitleaksVersion + `"`},
		"version fails":   {Options{Binary: writeScript(t, "#!/bin/sh\nexit 3\n")}, File{}, noBase, "gitleaks version: exit status 3"},
		"scan fails":      {Options{Binary: fakeGitleaks(t, GitleaksVersion, "echo bad >&2; exit 1")}, File{}, noBase, "gitleaks dir: exit status 1: bad"},
		"logged error":    {Options{Binary: fakeGitleaks(t, GitleaksVersion, "echo 'could not read' >&2; echo '[]'")}, File{}, noBase, "gitleaks dir: could not read"},
		"timeout":         {Options{Binary: fakeGitleaks(t, GitleaksVersion, "exec /bin/sleep 5"), Timeout: 200 * time.Millisecond}, File{}, noBase, "timed out after 200ms"},
		"too much output": {Options{Binary: fakeGitleaks(t, GitleaksVersion, report("a.go")), MaxOutputBytes: 10}, File{}, noBase, "output over 10 bytes"},
		"not json":        {Options{Binary: fakeGitleaks(t, GitleaksVersion, "echo hush")}, File{}, noBase, "not the JSON report expected"},
		"unknown file":    {Options{Binary: fakeGitleaks(t, GitleaksVersion, report("b.go"))}, File{}, noBase, `unknown file "b.go"`},
		"unsafe path":     {Options{Binary: fakeGitleaks(t, GitleaksVersion, "echo '[]'")}, File{Path: "../x"}, noBase, "not a relative path"},
		"oversize":        {Options{Binary: fakeGitleaks(t, GitleaksVersion, "echo '[]'")}, File{Path: "a.go", Content: make([]byte, MaxSecretFileBytes+1)}, noBase, "over the 16777217-byte limit"},
		"base unreadable": {Options{Binary: fakeGitleaks(t, GitleaksVersion, report("a.go"))}, File{}, func(string) (File, bool, error) { return File{}, false, errors.New("no base") }, "no base"},
		"base scan fails": {Options{Binary: fakeGitleaks(t, GitleaksVersion, `/bin/grep -q gitleaks:allow a.go && exit 9; `+report("a.go"))}, File{}, okBase, "gitleaks dir: exit status 9"},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.file.Path == "" {
				tc.file = File{Path: "a.go", Content: []byte("x"), Added: []int{1}}
			}
			_, err := ScanSecrets(context.Background(), []File{tc.file}, GitleaksConfig{}, tc.base, tc.opts)
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "hush") {
				t.Errorf("error = %v, want one with %q", err, tc.want)
			}
			if name == "other version" && !errors.Is(err, ErrGitleaksVersion) {
				t.Errorf("error = %v, want ErrGitleaksVersion", err)
			}
		})
	}
}

func TestScanSecretsReadsAFileAtTheLimit(t *testing.T) {
	bin := fakeGitleaks(t, GitleaksVersion, "echo '[]'")
	files := []File{{Path: "a.go", Content: make([]byte, MaxSecretFileBytes), Added: []int{1}}}
	if _, err := ScanSecrets(context.Background(), files, GitleaksConfig{}, noBase, Options{Binary: bin}); err != nil {
		t.Error(err)
	}
}

func TestScanSecretsNeedsATemporaryDirectory(t *testing.T) {
	bin := fakeGitleaks(t, GitleaksVersion, "echo '[]'")
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "missing"))
	if _, err := ScanSecrets(context.Background(), []File{{Path: "a.go"}}, GitleaksConfig{}, noBase, Options{Binary: bin}); err == nil {
		t.Error("ScanSecrets succeeded without a temporary directory")
	}
}

func TestGitleaksVersionMatchesMise(t *testing.T) {
	data, err := os.ReadFile("../../mise.toml")
	if err != nil {
		t.Fatal(err)
	}
	if want := `"aqua:gitleaks/gitleaks" = "` + GitleaksVersion + `"`; !strings.Contains(string(data), want) {
		t.Errorf("mise.toml does not pin %s; content.GitleaksVersion and the pin must match", want)
	}
}
