package content

import (
	"context"
	"encoding/base64"
	"reflect"
	"strings"
	"testing"
)

// fakeKey is a private key's text, in pieces like the other fakes. Its last
// line is short.
var fakeKey = "-----BEGIN RSA " + "PRIVATE KEY-----\n" +
	strings.Repeat("MIIEpAIBAAKCAQEA1c7n9QmXfVw3uZ4hYt8bRk2sLdPq6eJxGoWiNaTyCvBzUM5H\n", 3) +
	"aZ9=\n-----END RSA " + "PRIVATE KEY-----"

// redactAll returns the redacted text of each file, and the lines of the
// secrets found in it.
func redactAll(t *testing.T, c GitleaksConfig, files ...File) (texts []string, lines [][]int) {
	t.Helper()
	got, err := RedactSecrets(context.Background(), files, c, Options{})
	if err != nil {
		t.Fatalf("these tests need gitleaks on PATH (mise install): %v", err)
	}
	if len(got) != len(files) {
		t.Fatalf("%d texts for %d files", len(got), len(files))
	}
	for i, r := range got {
		if a, b := strings.Count(string(r.Content), "\n"), strings.Count(string(files[i].Content), "\n"); a != b {
			t.Errorf("%s has %d line breaks, want %d", files[i].Path, a, b)
		}
		var at []int
		for _, f := range r.Secrets {
			if f.Trigger != SecretsTrigger || f.Path != files[i].Path || f.Rule == "" || f.Message == "" || strings.Contains(f.Message, "ghp_") {
				t.Errorf("finding = %+v", f)
			}
			at = append(at, f.Line)
		}
		texts, lines = append(texts, string(r.Content)), append(lines, at)
	}
	return texts, lines
}

func TestRedactSecretsRemovesASecretFromEveryText(t *testing.T) {
	t.Parallel()
	texts, lines := redactAll(t, GitleaksConfig{},
		File{Path: "a.txt", Content: []byte("one\n" + tokenLine(fakeToken) + "two\n")},
		File{Path: "a.txt", Content: []byte(tokenLine(otherToken))},
		// Alone, this text wouldn't be scanned as a token.
		File{Path: "b.txt", Content: []byte("it was x" + fakeToken + "x and x" + otherToken + "x")},
		File{Path: "empty.txt"},
	)
	want := []string{
		"one\ntoken = \"" + Redacted + "\"\ntwo\n",
		"token = \"" + Redacted + "\"\n",
		"it was x" + Redacted + "x and x" + Redacted + "x",
		"",
	}
	for i := range want {
		if texts[i] != want[i] {
			t.Errorf("text %d = %q, want %q", i, texts[i], want[i])
		}
	}
	if len(lines[0]) != 1 || lines[0][0] != 2 || len(lines[1]) != 1 || lines[1][0] != 1 || lines[3] != nil {
		t.Errorf("secrets at %v", lines)
	}
}

func TestRedactSecretsRemovesEveryLineOfAKey(t *testing.T) {
	t.Parallel()
	texts, _ := redactAll(t, GitleaksConfig{},
		File{Path: "key.txt", Content: []byte("before\n" + fakeKey + "\nafter aZ9=\n")},
		File{Path: "part.txt", Content: []byte("removed\n" + strings.Split(fakeKey, "\n")[1] + "\nkept aZ9=\n")},
	)
	if texts[0] != "before\n"+strings.Repeat(Redacted+"\n", 6)+"after aZ9=\n" {
		t.Errorf("key.txt = %q", texts[0])
	}
	if texts[1] != "removed\n"+Redacted+"\nkept aZ9=\n" {
		t.Errorf("part.txt = %q", texts[1])
	}
}

func TestRedactSecretsRemovesAnEncodedSecret(t *testing.T) {
	t.Parallel()
	encoded := base64.StdEncoding.EncodeToString([]byte(tokenLine(fakeToken)))
	texts, lines := redactAll(t, GitleaksConfig{}, File{Path: "a.txt", Content: []byte("one\nvalue: " + encoded + "\ntwo")})
	if strings.Contains(texts[0], encoded) || !strings.HasPrefix(texts[0], "one\n") || !strings.HasSuffix(texts[0], "\ntwo") || lines[0] == nil {
		t.Errorf("text = %q, secrets at %v", texts[0], lines)
	}
}

func TestRedactSecretsUsesTheRepositorysRulesToo(t *testing.T) {
	t.Parallel()
	c := settings(t, map[string]string{
		// No built-in rules, and a rule for a short secret and for a path.
		".gitleaks.toml": "[[rules]]\nid = \"pin\"\ndescription = \"a pin\"\nregex = '''pin=(\\d{4})'''\nsecretGroup = 1\n" +
			"[[rules]]\nid = \"vault\"\ndescription = \"a vault\"\npath = '''\\.vault$'''\n" +
			"[allowlist]\npaths = ['''allowed''']\n",
		".gitleaksignore": "a.txt:github-pat:2\n",
	})
	texts, _ := redactAll(t, c,
		File{Path: "a.txt", Content: []byte("pin=4821\n" + strings.TrimSuffix(tokenLine(fakeToken), "\n") + " # gitleaks:allow\n4821")},
		File{Path: "allowed.txt", Content: []byte(tokenLine(otherToken))},
		File{Path: "x.vault", Content: []byte("all\nof it")},
	)
	want := []string{
		"pin=" + Redacted + "\ntoken = \"" + Redacted + "\" # gitleaks:allow\n4821",
		"token = \"" + Redacted + "\"\n",
		Redacted + "\n" + Redacted,
	}
	for i := range want {
		if texts[i] != want[i] {
			t.Errorf("text %d = %q, want %q", i, texts[i], want[i])
		}
	}
}

func TestRedactSecretsWhenAFileBecomesADirectory(t *testing.T) {
	t.Parallel()
	texts, _ := redactAll(t, GitleaksConfig{},
		File{Path: "x/a", Content: []byte(tokenLine(fakeToken))},
		File{Path: "x/a/b/c", Content: []byte(tokenLine(otherToken))},
		File{Path: "x/a/b", Content: []byte("old")},
		File{Path: "x/d", Content: []byte("beside")},
	)
	if strings.Contains(strings.Join(texts, ""), "ghp_") || texts[2] != "old" || texts[3] != "beside" {
		t.Errorf("texts = %q", texts)
	}
}

func TestBatches(t *testing.T) {
	var files []File
	for _, p := range []string{"x/a", "x/b", "x/a", "x/a/c", "x", "x/a"} {
		files = append(files, File{Path: p})
	}
	got := batches(files)
	if want := [][]int{{0, 1}, {2}, {3}, {4}, {5}}; !reflect.DeepEqual(got, want) {
		t.Errorf("batches = %v, want %v", got, want)
	}
}

func TestRedactOverlappingSecrets(t *testing.T) {
	f := File{Path: "a", Content: []byte("k=aaaaaaaaabcd")}
	leaks := []leak{{RuleID: "a", Secret: "aaaaaaaa", StartLine: 1, EndLine: 1}, {RuleID: "b", Secret: "aaaaaaaaabcd", StartLine: 1, EndLine: 1}}
	got := redact(f, leaks, sharedParts([][]leak{leaks}))
	if string(got.Content) != "k="+Redacted || len(got.Secrets) != 2 {
		t.Errorf("redaction = %q, %+v", got.Content, got.Secrets)
	}
}

func TestRedactChecksEveryLeak(t *testing.T) {
	leaks := []leak{{Secret: "decoded", StartLine: 1, EndLine: 1}, {Secret: "4821", StartLine: 2, EndLine: 2}}
	got := redact(File{Content: []byte("ZGVj\npin=4821")}, leaks, nil)
	if want := Redacted + "\npin=" + Redacted; string(got.Content) != want {
		t.Errorf("text = %q, want %q", got.Content, want)
	}
}

func TestSharedParts(t *testing.T) {
	got := sharedParts([][]leak{{{Secret: "1234567"}, {Secret: "bbbbbbbb\n short "}}, {{Secret: "aaaaaaaa"}, {Secret: "bbbbbbbb"}, {Secret: "ccccccccc"}}})
	if want := []string{"ccccccccc", "aaaaaaaa", "bbbbbbbb"}; !reflect.DeepEqual(got, want) {
		t.Errorf("parts = %q, want %q", got, want)
	}
}

func TestRedactAReportItCannotPlace(t *testing.T) {
	for name, l := range map[string]leak{
		"no secret":     {StartLine: 2, EndLine: 2},
		"past the end":  {Secret: "elsewhere", StartLine: 2, EndLine: 9},
		"half a secret": {Secret: "two\nelsewhere", StartLine: 2, EndLine: 3},
	} {
		got := string(redact(File{Content: []byte("one\ntwo\nthree")}, []leak{l}, nil).Content)
		if !strings.HasPrefix(got, "one\n"+Redacted) || (l.EndLine > 2) == strings.Contains(got, "three") {
			t.Errorf("%s: text = %q", name, got)
		}
	}
}

func TestRedactSecretsErrors(t *testing.T) {
	files := []File{{Path: "a.txt", Content: []byte("x")}}
	if got, err := RedactSecrets(context.Background(), files, GitleaksConfig{}, Options{Binary: "no-such-binary"}); err == nil || got != nil {
		t.Errorf("no binary: %v, %v", got, err)
	}
	if got, err := RedactSecrets(context.Background(), []File{{Path: "/a/b"}, {Path: "/a/b/c"}}, GitleaksConfig{}, Options{}); err == nil || got != nil {
		t.Errorf("absolute path: %v, %v", got, err)
	}
	broken := GitleaksConfig{configs: [][]byte{[]byte("[[rules]]\nid = \"x\"\nregex = '''('''\n")}}
	if got, err := RedactSecrets(context.Background(), files, broken, Options{}); err == nil || got != nil {
		t.Errorf("broken config: %v, %v", got, err)
	}
}
