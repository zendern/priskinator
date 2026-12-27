//go:build ignore

// verdict-cards writes the rating images the verdict comment links to. Each
// card shows the logo's face for the risk, the merge risk, whether a human must review, and a low/medium/high
// track with a dot for where the score alone falls: which tier, and how far
// into it in five steps. When a rule or the AI raised the risk above the score, an
// arrow runs from the dot to the final tier, and a note says so.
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

type theme struct {
	name, panel, border, fg, muted string
	colours                        map[string]string
}

var themes = []theme{
	{"light", "#f6f8fa", "#d1d9e0", "#1f2328", "#59636e", map[string]string{"low": "#1a7f37", "medium": "#9a6700", "high": "#cf222e"}},
	{"dark", "#161b22", "#30363d", "#e6edf3", "#8d96a0", map[string]string{"low": "#3fb950", "medium": "#d29922", "high": "#f85149"}},
}

var tiers = []string{"low", "medium", "high"}

// Every card is width by 104.
const width = 380

// Track geometry: three segments of width segW starting at trackX.
const (
	trackX = 108
	segW   = 82
	segGap = 4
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
	text := func(x, y, size, weight int, fill, anchor, words string) {
		fmt.Fprintf(&b, `<text x="%d" y="%d" fill="%s" %s font-size="%d" font-weight="%d" text-anchor="%s">%s</text>`, x, y, fill, font, size, weight, anchor, words)
	}
	// Whether a human must review comes first: it is what the reader acts on.
	icon := fmt.Sprintf(`<path d="M-7 0 l5 5 l9 -11" fill="none" stroke="%s" stroke-width="3" stroke-linecap="round" stroke-linejoin="round"/>`, t.colours["low"])
	label := "No human review needed"
	if review {
		icon = fmt.Sprintf(`<g fill="none" stroke="%s" stroke-width="2.6" stroke-linecap="round"><circle cx="0" cy="-4" r="4"/><path d="M-7 8 a7 7 0 0 1 14 0"/></g>`, t.fg)
		label = "Human review required"
	}
	fmt.Fprintf(&b, `<g transform="translate(%d,21)">%s</g>`, trackX+8, icon)
	text(trackX+24, 28, 18, 700, t.fg, "start", label)
	text(trackX, 47, 14, 700, t.colours[risk], "start", strings.ToUpper(risk[:1])+risk[1:]+" merge risk")

	for i, name := range tiers {
		fill := t.border
		if i == tier {
			fill = t.colours[name]
		}
		fmt.Fprintf(&b, `<rect x="%d" y="70" width="%d" height="6" rx="3" fill="%s"/>`, segX(i), segW, fill)
	}
	dot := segX(tier) + 6 + step*(segW-12)/(steps-1)
	fmt.Fprintf(&b, `<circle cx="%d" cy="73" r="6" fill="%s" stroke="%s" stroke-width="2"/>`, dot, t.fg, t.panel)
	text(trackX, 94, 11, 400, t.muted, "start", "score: "+tiers[tier])
	if ri > tier {
		to := segX(ri) + segW/2
		fmt.Fprintf(&b, `<defs><marker id="head" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse"><path d="M0 0 L10 5 L0 10 z" fill="%s"/></marker></defs>`, t.colours[risk])
		fmt.Fprintf(&b, `<path d="M%d 64 Q%d 46 %d 67" fill="none" stroke="%s" stroke-width="2" stroke-dasharray="4 3" marker-end="url(#head)"/>`, dot, (dot+to)/2, to, t.colours[risk])
		text(segX(2)+segW, 94, 11, 600, t.colours[risk], "end", "raised to "+risk+" by a rule")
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
