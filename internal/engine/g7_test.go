package engine

import (
	"context"
	"slices"
	"testing"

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
