package engine

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/zendern/priskinator/internal/changeset"
	"github.com/zendern/priskinator/internal/content"
	"github.com/zendern/priskinator/internal/testgit"
	"github.com/zendern/priskinator/internal/verdict"
)

// TestEvaluateRunsTheShippedG7Rules replays a pull request that turns off
// TLS verification outside the security paths, through the shipped rules
// (ADR 0035, #26). A fake password in a test file doesn't fire.
func TestEvaluateRunsTheShippedG7Rules(t *testing.T) {
	r := testgit.New(t)
	r.Write("client/client.go", "package client\n\nimport \"crypto/tls\"\n\nvar Config = &tls.Config{}\n")
	base := r.Commit("base")
	r.Write("client/client.go", "package client\n\nimport \"crypto/tls\"\n\nvar Config = &tls.Config{InsecureSkipVerify: true}\n")
	r.Write("client/client_test.go", "package client\n\nconst testPassword = \"hunter22\"\n")
	head := r.Commit("head")

	v := Evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: head})
	if v.Evaluation != verdict.EvaluationOK || slices.Contains(v.NotEvaluated, "G7.security-content") {
		t.Fatalf("Evaluate = %+v, want a computed verdict with G7 content checked", v)
	}
	want := verdict.Reason{Rule: "G7.security-content", File: "client/client.go", Detail: "line 5: TLS certificate verification turned off (go-tls-verify-off)"}
	for _, reason := range v.Reasons {
		if reason.Rule == "G7.security-content" && reason != want {
			t.Errorf("unexpected G7 reason %+v", reason)
		}
	}
	if !slices.Contains(v.Reasons, want) || v.Risk != "high" {
		t.Fatalf("risk %s, reasons %+v; want high with %+v", v.Risk, v.Reasons, want)
	}
}

// TestEvaluateFlagsARemovedAuthGuard replays a pull request that drops a
// guard from one view, moves another view to a new file with its guard, and
// deletes a third file (#26). Only the dropped guard fires, on its removed
// line.
func TestEvaluateFlagsARemovedAuthGuard(t *testing.T) {
	r := testgit.New(t)
	r.Write("app/views.py", "from auth import login_required\n\n\n@login_required\ndef account(request):\n    pass\n")
	r.Write("app/admin.py", "@login_required\ndef admin(request):\n    return render(request, \"admin.html\", {\"title\": \"Admin\", \"items\": items})\n")
	r.Write("app/old.py", "@login_required\ndef old(request):\n    pass\n")
	base := r.Commit("base")
	r.Write("app/views.py", "from auth import login_required\n\n\ndef account(request):\n    pass\n")
	r.Git("mv", "app/admin.py", "app/staff.py")
	r.Write("app/staff.py", "@login_required\ndef admin(request):\n    return render(request, \"admin.html\", {\"title\": \"Staff\", \"items\": items})\n")
	r.Git("rm", "-q", "app/old.py")
	head := r.Commit("head")

	v := Evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: head})
	if v.Evaluation != verdict.EvaluationOK {
		t.Fatalf("Evaluate = %+v, want a computed verdict", v)
	}
	want := verdict.Reason{Rule: "G7.security-content", File: "app/views.py", Detail: "removed line 4: auth guard removed (python-auth-guard-removed)"}
	var got []verdict.Reason
	for _, reason := range v.Reasons {
		if reason.Rule == "G7.security-content" {
			got = append(got, reason)
		}
	}
	if len(got) != 1 || got[0] != want {
		t.Fatalf("G7 reasons = %+v, want only %+v", got, want)
	}
}

func TestEvaluateFailsClosedOnAnOversizeBaseFile(t *testing.T) {
	r := testgit.New(t)
	r.Write("a.py", "@login_required\ndef a():\n    pass\n#"+strings.Repeat("x", content.MaxFileBytes)+"\n")
	base := r.Commit("base")
	r.Write("a.py", "def a():\n    pass\n")
	head := r.Commit("head")

	v := Evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: head})
	if v.Evaluation != verdict.EvaluationDegraded || !strings.Contains(v.Error, "limit") {
		t.Fatalf("Evaluate = %+v, want the oversize base copy to fail closed", v)
	}
}

func TestBaseScannable(t *testing.T) {
	removed := []changeset.Hunk{{Removed: []changeset.Line{{Line: 1, Text: "x"}}}}
	ok := changeset.File{Path: "a.py", Status: changeset.StatusModified, OldMode: changeset.ModeRegular, NewMode: changeset.ModeRegular, Hunks: removed}
	if !baseScannable(ok) {
		t.Fatal("a modified regular file with removed lines should be scanned")
	}
	exec := ok
	exec.OldMode = changeset.ModeExecutable
	if !baseScannable(exec) {
		t.Fatal("an executable file should be scanned")
	}
	for name, edit := range map[string]func(*changeset.File){
		"no removed lines": func(f *changeset.File) { f.Hunks = nil },
		"added":            func(f *changeset.File) { f.Status = changeset.StatusAdded },
		"deleted":          func(f *changeset.File) { f.Status = changeset.StatusDeleted },
		"binary":           func(f *changeset.File) { f.Binary = true },
		"lfs":              func(f *changeset.File) { f.LFS = true },
		"was a symlink":    func(f *changeset.File) { f.OldMode = changeset.ModeSymlink },
	} {
		f := ok
		edit(&f)
		if baseScannable(f) {
			t.Errorf("%s: scanned", name)
		}
	}
	if basePath(changeset.File{Path: "b.py", OldPath: "a.py"}) != "a.py" || basePath(ok) != "a.py" {
		t.Fatal("basePath")
	}
	if got := removedLines(changeset.File{Hunks: []changeset.Hunk{{Removed: []changeset.Line{{Line: 2}, {Line: 3}}}, {Removed: []changeset.Line{{Line: 9}}}}}); !slices.Equal(got, []int{2, 3, 9}) {
		t.Fatalf("removedLines = %v", got)
	}
}
