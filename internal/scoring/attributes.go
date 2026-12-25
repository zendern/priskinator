package scoring

import (
	"fmt"
	"slices"
	"strings"

	"github.com/zendern/priskinator/internal/policy"
)

// Generated holds the paths a base-branch .gitattributes marks as generated or
// vendored (linguist-generated, linguist-vendored), which scoring leaves out
// (ADR 0007).
type Generated struct {
	include []string
	exclude []string
}

// ParseAttributes reads the linguist-generated and linguist-vendored
// attributes from a .gitattributes file. A path is generated when it matches a
// line that sets either attribute and no line that unsets one. That is
// stricter than git's last-match-wins, so an unset line anywhere keeps a path
// scored. Macro definitions, quoted patterns, and directory patterns (which
// never match files in .gitattributes) are skipped.
func ParseAttributes(data []byte) Generated {
	var g Generated
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || strings.HasPrefix(fields[0], "#") || strings.HasPrefix(fields[0], "[attr]") ||
			strings.HasPrefix(fields[0], `"`) || strings.HasSuffix(fields[0], "/") {
			continue
		}
		glob := toGlob(fields[0])
		for _, attr := range fields[1:] {
			set, ok := linguist(attr)
			if !ok {
				continue
			}
			if set {
				g.include = append(g.include, glob)
			} else {
				g.exclude = append(g.exclude, glob)
			}
		}
	}
	return g
}

// linguist reports whether attr sets or unsets a linguist generated or
// vendored attribute.
func linguist(attr string) (set, ok bool) {
	name, value, hasValue := strings.Cut(attr, "=")
	set = !hasValue || value == "true"
	if strings.HasPrefix(name, "-") || strings.HasPrefix(name, "!") {
		name, set = name[1:], false
	}
	return set, name == "linguist-generated" || name == "linguist-vendored"
}

// toGlob turns a gitattributes pattern into a doublestar glob: a leading slash
// anchors it at the root, and a pattern with no slash matches at any depth.
func toGlob(pattern string) string {
	if strings.HasPrefix(pattern, "/") {
		return pattern[1:]
	}
	if !strings.Contains(pattern, "/") {
		return "**/" + pattern
	}
	return pattern
}

// Matches reports whether p is generated or vendored.
func (g Generated) Matches(p string) bool {
	return matchAny(g.include, p, false, false) && !matchAny(g.exclude, p, false, false)
}

// Guard holds what the repository itself leaves out of scoring, its
// .gitattributes linguist marks and its repo policy's exclude_paths, to the
// baseline's limits (ADR 0037), and returns gen without the marks it refuses.
// A catch-all mark is refused. Then marks, followed by res.RepoExcludes, are
// admitted in order while together they cover at most
// scoring.exclude_limits.max_tracked_share percent of tracked, the files at
// the base commit. Breadth is judged against the repository, not the change,
// because a change that only touches assets is all assets. Each refusal is
// reported on res and fires policy-weakening-attempt. Org and default
// exclusions are trusted, so they are neither judged nor counted.
func Guard(res *policy.Result, gen Generated, tracked []string) Generated {
	share := res.Policy.Scoring.ExcludeLimits.MaxTrackedShare
	covered := map[string]bool{}
	// admit adds the tracked files match covers when the total stays within
	// the share, and otherwise says why not.
	admit := func(match func(string) bool) string {
		var add []string
		for _, f := range tracked {
			if !covered[f] && match(f) {
				add = append(add, f)
			}
		}
		n := len(covered) + len(add)
		if share != nil && n*100 > *share*len(tracked) {
			return fmt.Sprintf("with it, the repository's exclusions cover %d of the %d files tracked at the base commit (%d%%), over the %d%% limit",
				n, len(tracked), (n*100+len(tracked)-1)/len(tracked), *share)
		}
		for _, f := range add {
			covered[f] = true
		}
		return ""
	}

	out := Generated{exclude: gen.exclude}
	for _, g := range gen.include {
		why := "it names no directory, file name or extension, so it matches every path"
		if !policy.CatchAll(g) {
			why = admit(func(f string) bool {
				return matchAny([]string{g}, f, false, false) && !matchAny(gen.exclude, f, false, false)
			})
		}
		if why != "" {
			res.Refuse(AttributesPath, "ignores the linguist-generated or linguist-vendored mark on "+g+": "+why)
			continue
		}
		out.include = append(out.include, g)
	}
	for _, p := range slices.Clone(res.RepoExcludes) {
		if why := admit(func(f string) bool { return matchAny([]string{p}, f, false, false) }); why != "" {
			res.DropExclude(p, why)
		}
	}
	return out
}

// AttributesPath is where Guard reports a refused linguist mark.
const AttributesPath = ".gitattributes"
