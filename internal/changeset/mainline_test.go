package changeset

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/zendern/priskinator/internal/testgit"
)

func TestMainline(t *testing.T) {
	r := testgit.New(t)
	root := r.Git("rev-parse", "HEAD")
	r.Write("a", "1\n")
	squash := r.Commit("feat: a (#1)")
	r.Git("checkout", "-q", "-b", "topic")
	r.Write("b", "1\n")
	r.Commit("on the topic branch, not the mainline")
	r.Git("checkout", "-q", "main")
	r.Git("merge", "-q", "--no-ff", "-m", "Merge pull request #2 from zendern/topic\n\nThe title\n\ncommit abc", "topic")
	merge := r.Git("rev-parse", "HEAD")

	got, err := Mainline(context.Background(), r.Dir, merge, Options{})
	if err != nil {
		t.Fatal(err)
	}
	when := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range got {
		if !got[i].Committed.Equal(when) {
			t.Errorf("commit %d made at %s, want %s", i, got[i].Committed, when)
		}
		if !got[i].Authored.Equal(when) {
			t.Errorf("commit %d authored at %s, want %s", i, got[i].Authored, when)
		}
		got[i].Committed, got[i].Authored = time.Time{}, time.Time{}
	}
	want := []MainlineCommit{
		{SHA: merge, Parent: squash, Merge: true, Subject: "Merge pull request #2 from zendern/topic", Body: "The title\n\ncommit abc\n"},
		{SHA: squash, Parent: root, Subject: "feat: a (#1)"},
		{SHA: root, Subject: "root"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestMainlineErrors(t *testing.T) {
	r := testgit.New(t)
	head := r.Git("rev-parse", "HEAD")
	broken := testgit.New(t)
	parent := broken.Git("rev-parse", "HEAD")
	broken.Write("a", "1\n")
	child := broken.Commit("child")
	if err := os.Remove(filepath.Join(broken.Dir, ".git", "objects", parent[:2], parent[2:])); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		dir, head string
		opts      Options
		want      string
	}{
		"no git":           {r.Dir, head, Options{Git: "/no/such/git"}, "no such file"},
		"not a commit ID":  {r.Dir, "main", Options{}, "not a full commit ID"},
		"missing ancestor": {broken.Dir, child, Options{}, "list history"},
	} {
		if _, err := Mainline(context.Background(), tc.dir, tc.head, tc.opts); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error = %v, want %q", name, err, tc.want)
		}
	}
}

func TestParseMainlineRejectsUnexpectedOutput(t *testing.T) {
	const good = "commit abc\nabc\x00\x002026-01-01T00:00:00Z\x002026-01-01T00:00:00Z\x00s\x00b\x00\n"
	if got, err := parseMainline([]byte(good)); err != nil || len(got) != 1 {
		t.Fatalf("parseMainline(%q) = %v, %v", good, got, err)
	}
	for in, want := range map[string]string{
		"":                           "unexpected history output",
		"not the format\n":           `unexpected history output "not the format\n"`,
		good + "commit d\nd\x00\x00": "unexpected history output",
		"commit abc\nabc\x00\x00yesterday\x002026-01-01T00:00:00Z\x00s\x00b\x00\n": "commit abc:",
		"commit abc\nabc\x00\x002026-01-01T00:00:00Z\x00yesterday\x00s\x00b\x00\n": "commit abc:",
	} {
		if got, err := parseMainline([]byte(in)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("parseMainline(%q) = %v, %v, want error %q", in, got, err, want)
		}
	}
}
