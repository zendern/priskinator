package content

import (
	"cmp"
	"context"
	"path"
	"slices"
	"strings"
)

// Redacted stands where RedactSecrets removed a secret.
const Redacted = "[secret removed]"

// minShared is the shortest part of a secret that is removed wherever it
// appears. A shorter part, such as the end of a private key, is removed only
// from the lines gitleaks reported, since it could match ordinary text.
const minShared = 8

// Redaction is a text without its secrets.
type Redaction struct {
	// Content has as many lines as the original.
	Content []byte
	// Secrets are what gitleaks found in this text, without the secrets.
	Secrets []Finding
}

// RedactSecrets returns files, in order, without the secrets gitleaks finds in
// any of them. It looks with gitleaks' built-in rules and with config's own, so
// a repository's settings can add rules but can't keep a secret in. For the
// same reason accepted secrets are removed too (ADR 0047).
//
// A secret found in one file is removed from all of them. Two files may share
// a path, such as a file before and after the change. Any failure is an error,
// as in ScanSecrets.
func RedactSecrets(ctx context.Context, files []File, config GitleaksConfig, opts Options) ([]Redaction, error) {
	opts = withDefaults(opts)
	if opts.Binary == "" {
		opts.Binary = "gitleaks"
	}
	var err error
	if opts.Binary, err = lookPath("gitleaks", opts.Binary); err != nil {
		return nil, err
	}
	configs := []GitleaksConfig{{}}
	if len(config.configs) > 0 {
		configs = append(configs, config)
	}
	found := make([][]leak, len(files))
	for _, batch := range batches(files) {
		list := make([]File, 0, len(batch))
		for _, i := range batch {
			list = append(list, files[i])
		}
		for _, c := range configs {
			leaks, err := findLeaks(ctx, list, c, opts)
			if err != nil {
				return nil, err
			}
			for _, l := range leaks {
				at := slices.IndexFunc(list, func(f File) bool { return f.Path == l.File })
				found[batch[at]] = append(found[batch[at]], l)
			}
		}
	}

	shared := sharedParts(found)
	out := make([]Redaction, 0, len(files))
	for i, f := range files {
		out = append(out, redact(f, found[i], shared))
	}
	return out, nil
}

// batches groups the indexes of files so that each group can be written to one
// directory: no path is there twice, or is both a file and a directory.
func batches(files []File) [][]int {
	var out [][]int
	var taken []map[string]bool // by group: each path, true for a file
	for i, f := range files {
		n := slices.IndexFunc(taken, func(t map[string]bool) bool { return fits(t, f.Path) })
		if n < 0 {
			n = len(out)
			out, taken = append(out, nil), append(taken, map[string]bool{})
		}
		out[n] = append(out[n], i)
		taken[n][f.Path] = true
		for dir := path.Dir(f.Path); dir != "." && dir != "/"; dir = path.Dir(dir) {
			taken[n][dir] = false
		}
	}
	return out
}

// fits reports whether name can be written beside the paths in taken.
func fits(taken map[string]bool, name string) bool {
	if _, ok := taken[name]; ok {
		return false
	}
	for dir := path.Dir(name); dir != "." && dir != "/"; dir = path.Dir(dir) {
		if taken[dir] {
			return false
		}
	}
	return true
}

// parts returns the lines of a secret, without the space around them.
func parts(secret string) []string {
	var out []string
	for line := range strings.Lines(secret) {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}

// sharedParts returns the parts to remove everywhere, longest first, so that a
// secret that contains another is removed whole.
func sharedParts(found [][]leak) []string {
	var out []string
	for _, leaks := range found {
		for _, l := range leaks {
			for _, p := range parts(l.Secret) {
				if len(p) >= minShared {
					out = append(out, p)
				}
			}
		}
	}
	slices.SortFunc(out, func(a, b string) int {
		return cmp.Or(len(b)-len(a), strings.Compare(a, b))
	})
	return slices.Compact(out)
}

// redact removes from f the shared parts, and the short parts of leaks, which
// were found in it.
func redact(f File, leaks []leak, shared []string) Redaction {
	lines := strings.Split(string(f.Content), "\n")
	blank := make([]bool, len(lines))
	short := make([][]string, len(lines))
	var out Redaction
	for _, l := range leaks {
		first, last := l.StartLine-1, min(l.EndLine, len(lines))
		if l.StartLine == 0 {
			// The rule matched the path, so the whole file is the secret.
			first, last = 0, len(lines)
		}
		out.Secrets = append(out.Secrets, Finding{Trigger: SecretsTrigger, Rule: l.RuleID, Path: f.Path, Line: l.StartLine, Message: l.Description})
		ps := parts(l.Secret)
		if l.StartLine == 0 || !holds(lines[first:last], ps) {
			// gitleaks also finds secrets it had to decode first, whose text is
			// not in the file as it reports it.
			for i := first; i < last; i++ {
				blank[i] = true
			}
			continue
		}
		for i := first; i < last; i++ {
			for _, p := range ps {
				if len(p) < minShared {
					short[i] = append(short[i], p)
				}
			}
		}
	}
	for i := range lines {
		if blank[i] {
			lines[i] = Redacted
			continue
		}
		for _, p := range shared {
			lines[i] = strings.ReplaceAll(lines[i], p, Redacted)
		}
		for _, p := range short[i] {
			lines[i] = strings.ReplaceAll(lines[i], p, Redacted)
		}
	}
	out.Content = []byte(strings.Join(lines, "\n"))
	slices.SortFunc(out.Secrets, compare)
	out.Secrets = slices.CompactFunc(out.Secrets, func(a, b Finding) bool { return compare(a, b) == 0 })
	return out
}

// holds reports whether every part is in one of lines, and there is one.
func holds(lines, parts []string) bool {
	for _, p := range parts {
		if !slices.ContainsFunc(lines, func(line string) bool { return strings.Contains(line, p) }) {
			return false
		}
	}
	return len(parts) > 0
}
