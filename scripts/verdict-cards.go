//go:build ignore

// verdict-cards writes the rating images the verdict comment links to. Each
// card shows the verdict's risk level and a low/medium/high track with a dot
// for where the score falls: which tier, and how far into it in five steps.
// The comment links them from this public repo, so repos that use priskinator,
// private ones and fork PRs included, show them without hosting or uploads.
//
// Files are named <risk>-<score tier>-<step>-<theme>.svg, plus
// <risk>-none-<theme>.svg for a verdict without a score. Run it with
// `mise run verdict-cards` after changing the design, and bump version when an
// existing card's look changes, so old comments keep the card they were posted
// with.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	version = "v1"
	steps   = 5
)

type theme struct{ name, bg, border, fg, muted string }

var themes = []theme{
	{"light", "#f6f8fa", "#d1d9e0", "#1f2328", "#59636e"},
	{"dark", "#161b22", "#30363d", "#e6edf3", "#8d96a0"},
}

var (
	tiers   = []string{"low", "medium", "high"}
	colours = map[string]string{"low": "#1a7f37", "medium": "#9a6700", "high": "#cf222e"}
)

const font = `font-family="-apple-system,Segoe UI,Helvetica,Arial,sans-serif"`

// card draws one image. tier is -1 for a verdict without a score.
func card(risk string, tier, step int, t theme) string {
	var track strings.Builder
	for i, name := range tiers {
		fill, opacity := t.border, "1"
		if i < tier {
			fill, opacity = colours[name], "0.45"
		}
		if i == tier {
			fill = colours[name]
		}
		fmt.Fprintf(&track, `<rect x="%d" y="40" width="60" height="8" rx="4" fill="%s" opacity="%s"/>`, 136+i*64, fill, opacity)
		fmt.Fprintf(&track, `<text x="%d" y="62" fill="%s" %s font-size="10" text-anchor="middle">%s</text>`, 166+i*64, t.muted, font, name)
	}
	if tier >= 0 {
		fmt.Fprintf(&track, `<circle cx="%d" cy="44" r="7" fill="%s" stroke="%s" stroke-width="2"/>`, 136+tier*64+6+step*12, t.fg, t.bg)
	}
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="340" height="72" viewBox="0 0 340 72" role="img" aria-label="%[1]s risk">
<rect x="0.5" y="0.5" width="339" height="71" rx="8" fill="%[3]s" stroke="%[4]s"/>
<rect x="14" y="18" width="106" height="36" rx="18" fill="%[2]s"/>
<text x="67" y="42" fill="#ffffff" %[7]s font-size="16" font-weight="700" text-anchor="middle">%[6]s</text>
<text x="136" y="28" fill="%[5]s" %[7]s font-size="14" font-weight="600">%[1]s risk</text>
%[8]s
</svg>
`, risk, colours[risk], t.bg, t.border, t.fg, strings.ToUpper(risk), font, track.String())
}

func main() {
	dir := filepath.Join("assets", "verdict", version)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fail(err)
	}
	write := func(name, svg string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(svg), 0o644); err != nil {
			fail(err)
		}
	}
	for _, risk := range tiers {
		for _, t := range themes {
			write(fmt.Sprintf("%s-none-%s.svg", risk, t.name), card(risk, -1, 0, t))
			for tier, name := range tiers {
				for step := range steps {
					write(fmt.Sprintf("%s-%s-%d-%s.svg", risk, name, step, t.name), card(risk, tier, step, t))
				}
			}
		}
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
