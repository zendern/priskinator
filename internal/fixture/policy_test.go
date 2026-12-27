package fixture

import "testing"

func TestPolicyYAML(t *testing.T) {
	if got := (Fixture{}).PolicyYAML(); got != nil {
		t.Errorf("no policy: got %q, want nil", got)
	}
	if got := (Fixture{Policy: map[string]any{"version": 1}}).PolicyYAML(); string(got) != "version: 1\n" {
		t.Errorf("policy: got %q", got)
	}
}

func TestOutcomePassed(t *testing.T) {
	if !(Outcome{}).Passed() || (Outcome{Problems: []string{"x"}}).Passed() {
		t.Error("an outcome passes only when it has no problems")
	}
}
