package report

import (
	"fmt"
	"io"
	"strings"

	"github.com/zendern/priskinator/internal/fixture"
)

// WriteOutcomes writes how each fixture did, with what a failed one got wrong,
// then the totals.
func WriteOutcomes(w io.Writer, outcomes []fixture.Outcome) error {
	var b strings.Builder
	failed := 0
	for _, o := range outcomes {
		if o.Passed() {
			fmt.Fprintf(&b, "ok    %s\n", o.Name)
			continue
		}
		failed++
		fmt.Fprintf(&b, "FAIL  %s (%s)\n", o.Name, o.Path)
		for _, p := range o.Problems {
			fmt.Fprintf(&b, "        %s\n", p)
		}
	}
	fmt.Fprintf(&b, "\n%d passed, %d failed\n", len(outcomes)-failed, failed)
	_, err := io.WriteString(w, b.String())
	return err
}
