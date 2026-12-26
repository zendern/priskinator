package content

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

const (
	// GitleaksVersion is the gitleaks release ScanSecrets runs. It refuses any
	// other, because the built-in rules change between releases (ADR 0039).
	// mise.toml pins the same version.
	GitleaksVersion = "8.30.1"
	// SecretsTrigger is the policy rule a secret fires.
	SecretsTrigger = "G7.secrets"
	// MaxSecretFileBytes is the largest file ScanSecrets reads. It is larger
	// than MaxFileBytes because every text file is scanned, and lockfiles and
	// data files are often over 1 MiB.
	MaxSecretFileBytes = 16_777_216 // 16 MiB

	gitleaksConfigPath = ".gitleaks.toml"
	gitleaksIgnorePath = ".gitleaksignore"
	// gitleaksAllow is the comment that makes gitleaks skip a line.
	gitleaksAllow = "gitleaks:allow"
	// maxExtends is how many configs gitleaks follows through extend.path.
	maxExtends = 2
)

// GitleaksConfig is a repository's own gitleaks settings: .gitleaks.toml with
// the files it extends, and .gitleaksignore. The zero value means gitleaks'
// built-in rules and nothing ignored.
type GitleaksConfig struct {
	// configs is .gitleaks.toml, then each file extended in turn.
	configs [][]byte
	// ignored holds .gitleaksignore's path:rule:line entries.
	ignored []string
}

// LoadGitleaksConfig reads the settings with read, which returns a file's
// content at the commit whose settings are trusted, and false when there is no
// such file. Never pass the head: a change could then hide its own secret.
func LoadGitleaksConfig(read func(path string) ([]byte, bool, error)) (GitleaksConfig, error) {
	var c GitleaksConfig
	data, ok, err := read(gitleaksConfigPath)
	if err != nil {
		return GitleaksConfig{}, err
	}
	for ok {
		next, rewritten, err := extends(data, configName(len(c.configs)+1))
		if err != nil {
			return GitleaksConfig{}, fmt.Errorf("read gitleaks config: %w", err)
		}
		if next == "" || len(c.configs) == maxExtends {
			c.configs = append(c.configs, data)
			break
		}
		c.configs = append(c.configs, rewritten)
		if data, ok, err = read(path.Clean(next)); err != nil {
			return GitleaksConfig{}, err
		}
		if !ok {
			return GitleaksConfig{}, fmt.Errorf("read gitleaks config: it extends %s, which is not in the base commit", next)
		}
	}
	ignore, _, err := read(gitleaksIgnorePath)
	if err != nil {
		return GitleaksConfig{}, err
	}
	c.ignored = parseIgnore(ignore)
	return c, nil
}

func configName(i int) string { return fmt.Sprintf("gitleaks-%d.toml", i) }

// extends returns the path a gitleaks config extends, or "", and the config
// with that path replaced by name beside the scanned files, so gitleaks reads
// the trusted copy and not the head's.
func extends(data []byte, name string) (next string, rewritten []byte, err error) {
	var doc map[string]any
	if err := toml.Unmarshal(data, &doc); err != nil {
		return "", nil, err
	}
	// gitleaks reads keys in any case.
	for key, value := range doc {
		table, ok := value.(map[string]any)
		if !ok || !strings.EqualFold(key, "extend") {
			continue
		}
		for k, v := range table {
			if p, ok := v.(string); ok && p != "" && strings.EqualFold(k, "path") {
				next = p
				table[k] = "../" + name
			}
		}
	}
	if next == "" {
		return "", nil, nil
	}
	rewritten, err = toml.Marshal(doc)
	return next, rewritten, err
}

// parseIgnore returns .gitleaksignore's path:rule:line entries. An entry that
// starts with a commit names a secret in one old commit, never in a later
// change, so it is left out.
func parseIgnore(data []byte) []string {
	var out []string
	for line := range strings.Lines(string(data)) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "#") || strings.Count(line, ":") != 2 {
			continue
		}
		out = append(out, strings.ReplaceAll(line, `\`, "/"))
	}
	return out
}

// mayAccept reports whether anything in f could be accepted, so most scans
// need no second run.
func (c GitleaksConfig) mayAccept(f File) bool {
	return bytes.Contains(f.Content, []byte(gitleaksAllow)) ||
		slices.ContainsFunc(c.ignored, func(entry string) bool { return strings.HasPrefix(entry, f.Path+":") })
}

// accepts reports whether l, found in the trusted copy f, was accepted there:
// by a gitleaks:allow comment on its lines or an entry in .gitleaksignore.
func (c GitleaksConfig) accepts(f File, l leak) bool {
	if slices.Contains(c.ignored, fmt.Sprintf("%s:%s:%d", f.Path, l.RuleID, l.StartLine)) {
		return true
	}
	for i, line := range strings.Split(string(f.Content), "\n") {
		if i+1 >= l.StartLine && i+1 <= l.EndLine && strings.Contains(line, gitleaksAllow) {
			return true
		}
	}
	return false
}

// leak is the part of one gitleaks finding ScanSecrets reads. Secret stays in
// this package: it must never reach a Finding, an error or a log.
type leak struct {
	RuleID      string
	Description string
	File        string
	Secret      string
	// StartLine is 0 for a rule that matches the path alone.
	StartLine int
	EndLine   int
}

// ScanSecrets runs gitleaks over files and returns the secrets that cover an
// added line, sorted by path, line and rule. No Finding holds the secret.
//
// config is the repository's settings before the change. A change can't hide
// its own secret: its copies of the settings are never read as settings, and
// its gitleaks:allow comments are ignored. A secret the base had already
// accepted, by such a comment or in .gitleaksignore, stays accepted when the
// change moves or edits its line. For that, base returns the base's copy of a
// file, given its head path, and false when it had none (ADR 0039).
//
// gitleaks runs like ast-grep in Scan: over copies in a temporary directory,
// with an empty environment, a timeout and an output cap, and any failure is
// an error.
func ScanSecrets(ctx context.Context, files []File, config GitleaksConfig, base func(path string) (File, bool, error), opts Options) ([]Finding, error) {
	if len(files) == 0 {
		return nil, nil
	}
	opts = withDefaults(opts)
	if opts.Binary == "" {
		opts.Binary = "gitleaks"
	}
	var err error
	if opts.Binary, err = lookPath("gitleaks", opts.Binary); err != nil {
		return nil, err
	}
	if err := checkGitleaksVersion(ctx, opts); err != nil {
		return nil, err
	}
	leaks, err := findLeaks(ctx, files, config, opts)
	if err != nil {
		return nil, err
	}
	byPath := make(map[string]File, len(files))
	for _, f := range files {
		byPath[f.Path] = f
	}
	var added []leak
	for _, l := range leaks {
		first, last := l.StartLine, l.EndLine
		if first == 0 {
			last = math.MaxInt
		}
		if line, ok := firstAdded(byPath[l.File].Added, first, last); ok {
			l.StartLine = line
			added = append(added, l)
		}
	}
	accepted, err := acceptedLeaks(ctx, added, config, base, opts)
	if err != nil {
		return nil, err
	}
	var findings []Finding
	for _, l := range added {
		if accepted[l.key(l.File)] {
			continue
		}
		findings = append(findings, Finding{Trigger: SecretsTrigger, Rule: l.RuleID, Path: l.File, Line: l.StartLine, Message: l.Description})
	}
	slices.SortFunc(findings, compare)
	return slices.CompactFunc(findings, func(a, b Finding) bool { return compare(a, b) == 0 }), nil
}

// leakKey identifies one secret in one file, wherever its line moves.
type leakKey struct{ path, rule, secret string }

func (l leak) key(path string) leakKey { return leakKey{path, l.RuleID, l.Secret} }

// acceptedLeaks returns which of the leaks found in the head the base had
// already accepted, by head path. It runs gitleaks over the base's copies of
// those files, when any of them could accept one.
func acceptedLeaks(ctx context.Context, leaks []leak, config GitleaksConfig, base func(string) (File, bool, error), opts Options) (map[leakKey]bool, error) {
	files := map[string]File{}         // by base path
	headPaths := map[string][]string{} // by base path: a copy shares its source
	seen := map[string]bool{}
	for _, l := range leaks {
		if seen[l.File] {
			continue
		}
		seen[l.File] = true
		f, ok, err := base(l.File)
		if err != nil {
			return nil, err
		}
		if ok && config.mayAccept(f) {
			files[f.Path] = f
			headPaths[f.Path] = append(headPaths[f.Path], l.File)
		}
	}
	if len(files) == 0 {
		return nil, nil
	}
	list := make([]File, 0, len(files))
	for _, f := range files {
		list = append(list, f)
	}
	old, err := findLeaks(ctx, list, config, opts)
	if err != nil {
		return nil, err
	}
	accepted := map[leakKey]bool{}
	for _, l := range old {
		if !config.accepts(files[l.File], l) {
			continue
		}
		for _, p := range headPaths[l.File] {
			accepted[l.key(p)] = true
		}
	}
	return accepted, nil
}

// findLeaks runs gitleaks over files and returns everything it finds, with
// real paths and line numbers.
func findLeaks(ctx context.Context, files []File, config GitleaksConfig, opts Options) ([]leak, error) {
	dir, err := os.MkdirTemp("", "priskinator-secrets-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()

	configs := config.configs
	if len(configs) == 0 {
		// Named explicitly, so gitleaks doesn't look for one among the files.
		configs = [][]byte{[]byte("[extend]\nuseDefault = true\n")}
	}
	for i, data := range configs {
		if err := os.WriteFile(filepath.Join(dir, configName(i)), data, 0o600); err != nil {
			return nil, err
		}
	}
	src := filepath.Join(dir, "src")
	copies, realPath := disguise(files)
	// One more byte than a file may have, for the line disguise adds.
	if _, err := writeFiles(src, copies, MaxSecretFileBytes+1); err != nil {
		return nil, err
	}
	out, stderr, err := runTool(ctx, "gitleaks", opts.Binary, src, opts.Timeout, opts.MaxOutputBytes,
		"dir", ".", "--config", filepath.Join(dir, configName(0)), "--ignore-gitleaks-allow",
		"--report-format=json", "--report-path=-", "--exit-code=0",
		"--log-level=error", "--no-banner", "--no-color")
	if err != nil {
		return nil, err
	}
	if stderr != "" {
		// gitleaks logs a file it couldn't read and carries on.
		return nil, fmt.Errorf("gitleaks dir: %s", stderr)
	}
	return parseLeaks(out, realPath)
}

// ErrGitleaksVersion is returned when the gitleaks found is not
// GitleaksVersion.
var ErrGitleaksVersion = errors.New("gitleaks version mismatch")

// checkGitleaksVersion fails unless the binary reports exactly
// GitleaksVersion.
func checkGitleaksVersion(ctx context.Context, opts Options) error {
	out, _, err := runTool(ctx, "gitleaks", opts.Binary, os.TempDir(), opts.Timeout, smallLimit, "version")
	if err != nil {
		return err
	}
	if got := strings.TrimSpace(string(out)); got != GitleaksVersion {
		return fmt.Errorf("%w: %s reports %q, want %q", ErrGitleaksVersion, opts.Binary, got, GitleaksVersion)
	}
	return nil
}

// skippedName matches the parts of a file name that make "gitleaks dir" treat
// a text file as an archive and skip it without a word. It looks for them
// anywhere in the name, so feature.branch.ts counts as brotli (.br).
var skippedName = regexp.MustCompile(`(?i)\.(7z|br|bz2|gz|lz|mz|rar|s2|sz|tar|xz|zip|zst|zz)`)

// disguise returns copies of files that "gitleaks dir" scans in full, and the
// real path of each copy. gitleaks skips a file named like an archive, and one
// that starts like a PDF or PostScript document, so a change could hide a
// secret with a file name or a first line. A .gitleaksignore at the top would
// be read as settings. Each copy therefore starts with an empty line, and such
// names have "_" for the dot; the rest of the path stays, so the paths in the
// repository's own gitleaks config still match.
func disguise(files []File) (copies []File, realPath map[string]string) {
	taken := make(map[string]bool, len(files))
	for _, f := range files {
		taken[f.Path] = true
	}
	realPath = make(map[string]string, len(files))
	for _, f := range files {
		dir, name := path.Split(f.Path)
		name = skippedName.ReplaceAllString(name, "_$1")
		if dir == "" && strings.EqualFold(name, gitleaksIgnorePath) {
			name = "_" + name[1:]
		}
		p := dir + name
		if p != f.Path {
			for taken[p] {
				name = "_" + name
				p = dir + name
			}
			taken[p] = true
		}
		realPath[p] = f.Path
		copies = append(copies, File{Path: p, Content: append([]byte("\n"), f.Content...)})
	}
	return copies, realPath
}

// parseLeaks reads gitleaks' JSON report and undoes what disguise did. A
// finding in a file ScanSecrets didn't pass is an error, since the output
// can't then be trusted. No error quotes the report, which holds secrets.
func parseLeaks(out []byte, realPath map[string]string) ([]leak, error) {
	var leaks []leak
	if err := json.Unmarshal(out, &leaks); err != nil {
		return nil, errors.New("read gitleaks output: not the JSON report expected")
	}
	for i := range leaks {
		l := &leaks[i]
		p, ok := realPath[filepath.ToSlash(filepath.Clean(l.File))]
		if !ok {
			return nil, fmt.Errorf("gitleaks reported unknown file %q", l.File)
		}
		l.File = p
		if l.StartLine > 0 {
			l.StartLine--
			l.EndLine--
		}
	}
	return leaks, nil
}
