// Package codeowners reads a CODEOWNERS file and says who owns the files a change touches (ADR 0044).
package codeowners

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/bmatcuk/doublestar/v4"
)

// Paths are where GitHub looks for the file. It uses the first one it finds.
var Paths = []string{".github/CODEOWNERS", "CODEOWNERS", "docs/CODEOWNERS"}

// MaxBytes is the largest file GitHub reads.
const MaxBytes = 3_145_728

// File is a parsed CODEOWNERS file.
type File []rule

type rule struct {
	globs  []string
	owners []string
}

// owner matches the ways to name one: @login, @org/team or an email address.
var owner = regexp.MustCompile(`^(@[A-Za-z0-9_-]+(/[A-Za-z0-9_][A-Za-z0-9._-]*)?|[^@\s]+@[^@\s]+)$`)

// Parse reads a CODEOWNERS file. Like GitHub, it skips a line that names an
// owner in no form it knows, so an earlier line can decide instead.
func Parse(data []byte) File {
	var f File
	for line := range strings.Lines(string(data)) {
		words := split(line)
		if len(words) == 0 || slices.ContainsFunc(words[1:], func(w string) bool { return !owner.MatchString(w) }) {
			continue
		}
		f = append(f, rule{globs: globs(words[0]), owners: words[1:]})
	}
	return f
}

// split returns the words of a line up to a comment. A backslash keeps a space
// in a path.
func split(line string) []string {
	var words []string
	var word strings.Builder
	end := func() {
		if word.Len() > 0 {
			words = append(words, word.String())
			word.Reset()
		}
	}
	escaped := false
	for _, r := range line {
		if escaped && r != ' ' {
			word.WriteByte('\\')
		}
		if r == '\\' && !escaped {
			escaped = true
			continue
		}
		if unicode.IsSpace(r) && !escaped {
			end()
			continue
		}
		if r == '#' && !escaped && word.Len() == 0 {
			break
		}
		word.WriteRune(r)
		escaped = false
	}
	end()
	return words
}

// literal escapes what doublestar reads as syntax and CODEOWNERS doesn't.
var literal = strings.NewReplacer(`\`, `\\`, `[`, `\[`, `]`, `\]`, `{`, `\{`, `}`, `\}`)

// globs translates a CODEOWNERS pattern. A pattern with a slash before its end
// starts at the root, and any other matches at every depth. Naming a directory
// covers all that is in it, except that a last segment of * covers only the
// files directly there.
func globs(pattern string) []string {
	path := strings.TrimSuffix(pattern, "/")
	glob := literal.Replace(strings.TrimPrefix(path, "/"))
	rooted := strings.Contains(path, "/")
	if !rooted {
		glob = "**/" + glob
	}
	inside := glob + "/**/*"
	if path != pattern {
		return []string{inside}
	}
	if rooted && (glob == "*" || strings.HasSuffix(glob, "/*")) {
		return []string{glob}
	}
	return []string{glob, inside}
}

// Owners returns who owns path: the owners on the last line that matches it.
// It is empty for a path nobody owns, which a line without owners can say.
func (f File) Owners(path string) []string {
	for _, r := range slices.Backward(f) {
		if slices.ContainsFunc(r.globs, func(g string) bool { return doublestar.MatchUnvalidated(g, path) }) {
			return r.owners
		}
	}
	return nil
}

// Owned is a set of owners and the changed paths they own. Any one of the
// owners can speak for the paths.
type Owned struct {
	Owners []string
	Paths  []string
}

// Group returns the owned paths by their set of owners, in the order the paths
// came. Paths nobody owns are left out.
func (f File) Group(paths []string) []Owned {
	var out []Owned
	for _, p := range paths {
		owners := f.Owners(p)
		if len(owners) == 0 {
			continue
		}
		i := slices.IndexFunc(out, func(o Owned) bool { return slices.Equal(o.Owners, owners) })
		if i < 0 {
			i = len(out)
			out = append(out, Owned{Owners: slices.Clone(owners)})
		}
		out[i].Paths = append(out[i].Paths, p)
	}
	return out
}
