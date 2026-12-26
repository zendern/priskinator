package report

import (
	"strings"
	"testing"

	"github.com/zendern/priskinator/internal/fixture"
)

func TestWriteOutcomes(t *testing.T) {
	var b strings.Builder
	err := WriteOutcomes(&b, []fixture.Outcome{
		{Name: "docs", Path: "a.yaml"},
		{Name: "payments", Path: "b.yaml", Problems: []string{"risk: got low", "missing trigger"}},
		{Name: "ci", Path: "c.yaml"},
	})
	want := "ok    docs\nFAIL  payments (b.yaml)\n        risk: got low\n        missing trigger\nok    ci\n\n2 passed, 1 failed\n"
	if err != nil || b.String() != want {
		t.Errorf("WriteOutcomes = %q, %v; want %q", b.String(), err, want)
	}
}
