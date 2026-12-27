package gate

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/zendern/priskinator/internal/engine"
)

func TestMergedPulls(t *testing.T) {
	when := time.Date(2026, time.May, 2, 0, 0, 0, 0, time.UTC)
	req := Request{Repository: "o/r", Getenv: func(string) string { return "" }, Transport: replies{
		"/repos/o/r/pulls":           `[{"number":7,"title":"Add x","updated_at":"2026-05-02T00:00:00Z","merged_at":"2026-05-02T00:00:00Z","merge_commit_sha":"abc"}]`,
		"/repos/o/r/pulls/7/commits": `[{"commit":{"message":"x\n\nWhy","author":{"date":"2026-05-02T00:00:00Z"}}}]`,
	}}
	got, err := MergedPulls(t.Context(), req, when, when.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if want := []engine.MergedPull{{Number: 7, Title: "Add x", Commit: "abc", MergedAt: when}}; !reflect.DeepEqual(got.List, want) {
		t.Errorf("list = %+v, want %+v", got.List, want)
	}
	commits, err := got.Commits(t.Context(), 7)
	if want := []engine.PullCommit{{Authored: when, Message: "x\n\nWhy"}}; err != nil || !reflect.DeepEqual(commits, want) {
		t.Errorf("commits = %+v, %v, want %+v", commits, err, want)
	}
	if _, err := got.Commits(t.Context(), 8); err == nil || !strings.Contains(err.Error(), "o/r#8") {
		t.Errorf("unknown pull request: error = %v", err)
	}

	if _, err := MergedPulls(t.Context(), req, when, when); err == nil || !strings.Contains(err.Error(), "not before") {
		t.Errorf("empty period: error = %v", err)
	}
	req.Repository = "nowhere"
	if _, err := MergedPulls(t.Context(), req, when, when.Add(time.Hour)); err == nil || !strings.Contains(err.Error(), "nowhere") {
		t.Errorf("bad repository: error = %v", err)
	}
}
