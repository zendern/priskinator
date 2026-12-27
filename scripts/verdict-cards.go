//go:build ignore

// verdict-cards writes the rating images the verdict comment links to. Each
// card shows the logo's face for the risk, the merge risk, whether a human must review, and a low/medium/high
// track with a dot for where the score alone falls: which tier, and how far
// into it in five steps. When a rule or the AI raised the risk above the score, an
// arrow runs from the dot to the final tier.
//
// The comment links them from this public repo, so repos that use priskinator,
// private ones and fork PRs included, show them without hosting or uploads.
//
// Files are named <risk>-<score tier>-<step>-<review>-<theme>.svg, where review
// is "review" or "noreview". A verdict with nothing to place on the track gets
// no card, only a heading. Run it with `mise run verdict-cards` after
// changing the design, and bump version when an existing card's look changes,
// so old comments keep the card they were posted with.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	version = "v2"
	steps   = 5
	font    = `font-family="-apple-system,Segoe UI,Helvetica,Arial,sans-serif"`
)

type theme struct{ name, panel, border, fg, muted string }

var themes = []theme{
	{"light", "#f6f8fa", "#d1d9e0", "#1f2328", "#59636e"},
	{"dark", "#161b22", "#30363d", "#e6edf3", "#8d96a0"},
}

var (
	tiers   = []string{"low", "medium", "high"}
	colours = map[string]string{"low": "#1a7f37", "medium": "#9a6700", "high": "#cf222e"}
)

// Every card is width by 104.
const width = 504

// Track geometry: three segments of width segW starting at trackX.
const (
	trackX = 234
	segW   = 76
	segGap = 6
)

func segX(i int) int { return trackX + i*(segW+segGap) }

// faces are the logo's face reacting to each risk: calm, skeptical, alarmed.
// They share the logo's 128 by 128 grid and colors (assets/logo).
var faces = map[string]struct{ brows, mouth, colour string }{
	"low":    {"M18 26H52M76 26H110", "M32 102Q64 124 96 102", "#2da44e"},
	"medium": {"M18 26H52M76 20Q94 2 113 16", "M32 107H96", "#e3a008"},
	"high":   {"M15 14Q34 0 52 18M76 20Q94 2 113 16", "M32 115Q64 93 96 115", "#e5484d"},
}

// face draws the face for a risk in a 72 by 72 box at (16, 16).
func face(risk string, t theme) string {
	f := faces[risk]
	return fmt.Sprintf(`<g transform="translate(16,16) scale(0.5625)" fill="none" stroke="%s" stroke-linecap="round">`, t.fg) +
		`<g stroke-width="13"><circle cx="35" cy="62" r="19"/><circle cx="93" cy="62" r="19"/><path d="M54 62H74"/></g>` +
		fmt.Sprintf(`<path d="%s" stroke-width="12"/><path d="%s" stroke="%s" stroke-width="15"/></g>`, f.brows, f.mouth, f.colour)
}

// card draws one image.
func card(risk string, tier, step int, review bool, t theme) string {
	ri := index(risk)
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%[1]d" height="104" viewBox="0 0 %[1]d 104" role="img" aria-label="%[2]s merge risk">`, width, risk)
	fmt.Fprintf(&b, `<rect x="0.5" y="0.5" width="%d" height="103" rx="10" fill="%s" stroke="%s"/>`, width-1, t.panel, t.border)
	b.WriteString(face(risk, t))
	fmt.Fprintf(&b, `<rect x="100" y="16" width="116" height="72" rx="10" fill="%s"/>`, colours[risk])
	fmt.Fprintf(&b, `<text x="158" y="46" fill="#ffffff" %s font-size="11" font-weight="600" text-anchor="middle" opacity="0.85">MERGE RISK</text>`, font)
	fmt.Fprintf(&b, `<text x="158" y="70" fill="#ffffff" %s font-size="20" font-weight="700" text-anchor="middle">%s</text>`, font, strings.ToUpper(risk))

	icon := fmt.Sprintf(`<path d="M-6 0 l4 4 l8 -9" fill="none" stroke="%s" stroke-width="2.2" stroke-linecap="round"/>`, colours["low"])
	label := "No human review needed"
	if review {
		icon = fmt.Sprintf(`<g fill="none" stroke="%s" stroke-width="1.8"><circle cx="0" cy="-4" r="3.5"/><path d="M-6 7 a6 6 0 0 1 12 0"/></g>`, t.fg)
		label = "Human review required"
	}
	fmt.Fprintf(&b, `<g transform="translate(%d,28)">%s</g>`, trackX+8, icon)
	fmt.Fprintf(&b, `<text x="%d" y="33" fill="%s" %s font-size="14" font-weight="600">%s</text>`, trackX+22, t.fg, font, label)

	for i, name := range tiers {
		fill := t.border
		if i == tier {
			fill = colours[name]
		}
		fmt.Fprintf(&b, `<rect x="%d" y="58" width="%d" height="8" rx="4" fill="%s"/>`, segX(i), segW, fill)
		fmt.Fprintf(&b, `<text x="%d" y="84" fill="%s" %s font-size="10" text-anchor="middle">%s</text>`, segX(i)+segW/2, t.muted, font, name)
	}
	dot := segX(tier) + 6 + step*(segW-12)/(steps-1)
	fmt.Fprintf(&b, `<circle cx="%d" cy="62" r="7" fill="%s" stroke="%s" stroke-width="2"/>`, dot, t.fg, t.panel)
	fmt.Fprintf(&b, `<text x="%d" y="98" fill="%s" %s font-size="10">score: %s</text>`, trackX, t.muted, font, tiers[tier])
	if ri > tier {
		to := segX(ri) + segW/2
		fmt.Fprintf(&b, `<defs><marker id="head" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse"><path d="M0 0 L10 5 L0 10 z" fill="%s"/></marker></defs>`, colours[risk])
		fmt.Fprintf(&b, `<path d="M%d 53 Q%d 34 %d 54" fill="none" stroke="%s" stroke-width="2" stroke-dasharray="4 3" marker-end="url(#head)"/>`, dot, (dot+to)/2, to, colours[risk])
		fmt.Fprintf(&b, `<text x="%d" y="98" fill="%s" %s font-size="10" font-weight="600" text-anchor="end">raised by a rule</text>`, segX(2)+segW, colours[risk], font)
	}
	b.WriteString("</svg>\n")
	return b.String()
}

func index(risk string) int {
	for i, name := range tiers {
		if name == risk {
			return i
		}
	}
	return -1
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
	for ri, risk := range tiers {
		for _, review := range []bool{true, false} {
			r := "noreview"
			if review {
				r = "review"
			}
			for _, t := range themes {
				// The score alone can't be above the final risk.
				for tier := 0; tier <= ri; tier++ {
					for step := range steps {
						write(fmt.Sprintf("%s-%s-%d-%s-%s.svg", risk, tiers[tier], step, r, t.name), card(risk, tier, step, review, t))
					}
				}
			}
		}
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
