package engine

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/zendern/priskinator/internal/changeset"
	"github.com/zendern/priskinator/internal/codeowners"
	"github.com/zendern/priskinator/internal/testgit"
)

func TestEvaluateFindsTheCodeOwners(t *testing.T) {
	r := testgit.New(t)
	r.Write(".github/CODEOWNERS", "* @all\n/src/ @o/core\n/old/ @o/legacy\n")
	r.Write("CODEOWNERS", "* @ignored\n")
	r.Write("old/a.txt", strings.Repeat("line\n", 20))
	r.Write("old/b.txt", strings.Repeat("text\n", 20))
	base := r.Commit("base")
	// The change names itself an owner, which counts only once it is merged.
	r.Write(".github/CODEOWNERS", "* @author\n")
	r.Write("src/new.go", "package src\n")
	if err := os.Rename(r.Dir+"/old/a.txt", r.Dir+"/src/a.txt"); err != nil {
		t.Fatal(err)
	}
	head := r.Commit("head")
	v := Evaluate(t.Context(), Request{Repo: r.Dir, Base: base, Head: head})
	want := []codeowners.Owned{
		{Owners: []string{"@all"}, Paths: []string{".github/CODEOWNERS"}},
		{Owners: []string{"@o/core"}, Paths: []string{"src/a.txt", "src/new.go"}},
		{Owners: []string{"@o/legacy"}, Paths: []string{"old/a.txt"}},
	}
	if v.EvaluationFailed() || !reflect.DeepEqual(v.CodeOwners, want) {
		t.Errorf("CodeOwners = %+v (error %q), want %+v", v.CodeOwners, v.Error, want)
	}
}

// A copy leaves the original as it was, so its owners have no say.
func TestOwnersLeavesOutACopiedFile(t *testing.T) {
	r := testgit.New(t)
	r.Write("docs/CODEOWNERS", "/a @x\n/b @y\n")
	base := r.Commit("base")
	cs := &changeset.ChangeSet{Files: []changeset.File{{Path: "b", OldPath: "a", Status: changeset.StatusCopied}}}
	got, err := owners(t.Context(), Request{Repo: r.Dir}, base, cs, changeset.Options{})
	if want := []codeowners.Owned{{Owners: []string{"@y"}, Paths: []string{"b"}}}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("owners = %+v, %v, want %+v", got, err, want)
	}
}

func TestEvaluateFailsClosedOnUnreadableCodeOwners(t *testing.T) {
	r := testgit.New(t)
	r.Write("target", "* @x\n")
	r.Symlink("target", "CODEOWNERS")
	base := r.Commit("base")
	r.Write("a.txt", "a\n")
	head := r.Commit("head")
	if v := Evaluate(t.Context(), Request{Repo: r.Dir, Base: base, Head: head}); !v.EvaluationFailed() || !strings.Contains(v.Error, "not a regular file") {
		t.Errorf("evaluation = %s, error %q, want it to fail closed", v.Evaluation, v.Error)
	}
}
