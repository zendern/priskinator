//go:build ignore

// verdict-cards writes the rating images the verdict comment links to: one SVG
// per risk level, each in a light and a dark version. The comment links them
// from this public repo, so repos that use priskinator, private ones and fork
// PRs included, show them without hosting or uploading anything.
//
// Run it with `mise run verdict-cards` after changing the design, and bump
// version below when an existing card's look changes, so old comments keep the
// card they were posted with.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const version = "v1"

type theme struct{ name, bg, border, fg, muted string }

var themes = []theme{
	{"light", "#f6f8fa", "#d1d9e0", "#1f2328", "#59636e"},
	{"dark", "#161b22", "#30363d", "#e6edf3", "#8d96a0"},
}

var risks = []struct{ name, colour string }{
	{"low", "#1a7f37"},
	{"medium", "#9a6700"},
	{"high", "#cf222e"},
}

func card(risk, colour string, t theme) string {
	steps := []string{"low", "medium", "high"}
	var dots strings.Builder
	for i, s := range steps {
		fill, op := t.border, "1"
		if s == risk {
			fill = colour
		}
		fmt.Fprintf(&dots, `<rect x="%d" y="44" width="56" height="6" rx="3" fill="%s" opacity="%s"/>`, 136+i*62, fill, op)
	}
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="340" height="64" viewBox="0 0 340 64" role="img" aria-label="%[1]s risk">
<rect x="0.5" y="0.5" width="339" height="63" rx="8" fill="%[3]s" stroke="%[4]s"/>
<rect x="14" y="14" width="106" height="36" rx="18" fill="%[2]s"/>
<text x="67" y="38" fill="#ffffff" font-family="-apple-system,Segoe UI,Helvetica,Arial,sans-serif" font-size="16" font-weight="700" text-anchor="middle">%[6]s</text>
<text x="136" y="32" fill="%[5]s" font-family="-apple-system,Segoe UI,Helvetica,Arial,sans-serif" font-size="15" font-weight="600">%[1]s risk</text>
%[7]s
</svg>
`, risk, colour, t.bg, t.border, t.fg, strings.ToUpper(risk), dots.String())
}

func main() {
	dir := filepath.Join("assets", "verdict", version)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for _, r := range risks {
		for _, t := range themes {
			path := filepath.Join(dir, r.name+"-"+t.name+".svg")
			if err := os.WriteFile(path, []byte(card(r.name, r.colour, t)), 0o644); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
		}
	}
}
