package content

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Limits Scan applies when Options leaves them unset.
const (
	// DefaultTimeout bounds each ast-grep run.
	DefaultTimeout = time.Minute
	// MaxFileBytes is the largest file Scan reads. The engine reads no more
	// from git, and a larger file fails the scan closed.
	MaxFileBytes = 1_048_576 // 1 MiB
	// defaultMaxOutput bounds what Scan reads back from ast-grep.
	defaultMaxOutput = 16_777_216 // 16 MiB
)

// Options say how to run ast-grep.
type Options struct {
	// Binary is the ast-grep executable; empty means ast-grep on PATH.
	Binary string
	// Timeout bounds each run; zero means DefaultTimeout.
	Timeout time.Duration
	// MaxOutputBytes bounds what Scan reads back; zero means 16 MiB.
	MaxOutputBytes int
}

// File is one changed file to scan: its content and the lines that count,
// in ascending order. For Scan, and the head side of ScanRemovals, that is
// the head's content and the lines the change added. For the base side of
// ScanRemovals it is the base's content and the lines the change removed,
// under the file's head path, so both sides of a rename pair up.
type File struct {
	// Path is the file's path in the repository, slash-separated.
	Path    string
	Content []byte
	Added   []int
}

// Finding is one rule match on an added line, or for a removal rule, on a
// removed line.
type Finding struct {
	// Trigger is the policy rule the match fires.
	Trigger string
	// Rule is the ast-grep rule that matched.
	Rule string
	Path string
	// Line is the first added line the match covers, or for Removed, the
	// first removed line, numbered in the base.
	Line int
	// Message is the rule's message.
	Message string
	// Removed marks a finding from ScanRemovals.
	Removed bool

	// text is the matched source, which ScanRemovals pairs on.
	text string
}

// ErrVersion is returned when the ast-grep found is not Version.
var ErrVersion = errors.New("ast-grep version mismatch")

// Scan runs pack's rules that fire on added lines over files with ast-grep
// and returns the matches that cover an added line, sorted by path, line and
// rule. A match only in removed or unchanged lines is ignored, and so are
// removal rules (see ScanRemovals). With no rules or no files it runs
// nothing.
//
// The files are written to a fresh temporary directory, so ast-grep never
// sees the repository, its configuration or its ignore files, and it runs
// with an empty environment, a timeout and a cap on its output. Any failure,
// including a version other than Version, is an error, so a rule that could
// not run is never read as a rule that found nothing (ADR 0003, ADR 0026).
func Scan(ctx context.Context, pack Pack, files []File, opts Options) ([]Finding, error) {
	found, err := scan(ctx, pack.Additions(), files, opts)
	return withoutText(found), err
}

// withoutText clears the matched text, which only pairing needs.
func withoutText(found []Finding) []Finding {
	for i := range found {
		found[i].text = ""
	}
	return found
}

// ScanRemovals runs pack's removal rules over both sides of a change: base
// holds the base's copies of files with removed lines, and head the head's
// copies with added lines. For each file and rule, matches on added lines
// cancel matches on removed lines, so moving a guard is not removing it;
// the removed matches left over are returned, numbered in the base, sorted
// by path, line and rule. Like Scan, any failure is an error. With no removal
// rules or no base files it runs nothing.
func ScanRemovals(ctx context.Context, pack Pack, base, head []File, opts Options) ([]Finding, error) {
	pack = pack.Removals()
	if len(pack.Rules) == 0 || len(base) == 0 {
		return nil, nil
	}
	removed, err := scan(ctx, pack, base, opts)
	if err != nil {
		return nil, err
	}
	added, err := scan(ctx, pack, head, opts)
	if err != nil {
		return nil, err
	}
	return withoutText(netRemovals(removed, added)), nil
}

// netRemovals pairs each added finding with a removed one of the same file
// and rule, first by matched text (a guard moved, or kept on an edited
// line), then any left over by count (a guard reworded), and marks the
// removed findings left unpaired Removed.
func netRemovals(removed, added []Finding) []Finding {
	type key struct{ path, rule string }
	byText := map[key]map[string]int{}
	for _, f := range added {
		k := key{f.Path, f.Rule}
		if byText[k] == nil {
			byText[k] = map[string]int{}
		}
		byText[k][f.text]++
	}
	var left []Finding
	for _, f := range removed {
		if n := byText[key{f.Path, f.Rule}][f.text]; n > 0 {
			byText[key{f.Path, f.Rule}][f.text] = n - 1
			continue
		}
		left = append(left, f)
	}
	spare := map[key]int{}
	for k, texts := range byText {
		for _, n := range texts {
			spare[k] += n
		}
	}
	var out []Finding
	for _, f := range left {
		k := key{f.Path, f.Rule}
		if spare[k] > 0 {
			spare[k]--
			continue
		}
		f.Removed = true
		out = append(out, f)
	}
	return out
}

func scan(ctx context.Context, pack Pack, files []File, opts Options) ([]Finding, error) {
	if len(pack.Rules) == 0 || len(files) == 0 {
		return nil, nil
	}
	matches, byPath, err := runRules(ctx, pack, files, opts)
	if err != nil {
		return nil, err
	}
	return findings(matches, byPath), nil
}

// findings keeps the matches that cover an added line, sorted by path, line
// and rule, without duplicates.
func findings(matches []match, files map[string]File) []Finding {
	var out []Finding
	for _, m := range matches {
		f := files[m.path]
		if line, ok := firstAdded(f.Added, m.Range.Start.Line+1, m.Range.End.Line+1); ok {
			out = append(out, Finding{Trigger: m.trigger, Rule: m.RuleID, Path: m.path, Line: line, Message: m.Message, text: strings.Join(strings.Fields(m.Text), " ")})
		}
	}
	slices.SortFunc(out, compare)
	return slices.CompactFunc(out, func(a, b Finding) bool { return compare(a, b) == 0 })
}

// runRules writes files to a fresh temporary directory, runs pack's rules
// over them with ast-grep there, and returns every match with the files by
// path. See Scan for how ast-grep is confined.
func runRules(ctx context.Context, pack Pack, files []File, opts Options) ([]match, map[string]File, error) {
	opts = withDefaults(opts)
	bin, err := locate(opts.Binary)
	if err != nil {
		return nil, nil, err
	}
	dir, err := os.MkdirTemp("", "priskinator-content-")
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()

	if err := checkVersion(ctx, bin, dir, opts); err != nil {
		return nil, nil, err
	}
	src := filepath.Join(dir, "src")
	byPath, err := writeFiles(src, files, MaxFileBytes)
	if err != nil {
		return nil, nil, err
	}
	// An empty project config, so ast-grep looks for none in the
	// directories above the temporary one.
	config := filepath.Join(dir, "sgconfig.yml")
	if err := os.WriteFile(config, []byte("ruleDirs: []\n"), 0o600); err != nil {
		return nil, nil, err
	}
	args := []string{
		"scan", "--config", config, "--inline-rules", pack.inline(), "--json=stream",
		"--no-ignore", "hidden", "--no-ignore", "dot", "--no-ignore", "exclude",
		"--no-ignore", "global", "--no-ignore", "parent", "--no-ignore", "vcs",
		"--",
	}
	for _, f := range files {
		args = append(args, filepath.FromSlash(f.Path))
	}
	out, err := run(ctx, bin, src, opts.Timeout, opts.MaxOutputBytes, args...)
	if err != nil {
		return nil, nil, err
	}
	matches, err := decode(out, pack, byPath)
	return matches, byPath, err
}

func withDefaults(opts Options) Options {
	if opts.Timeout <= 0 {
		opts.Timeout = DefaultTimeout
	}
	if opts.MaxOutputBytes <= 0 {
		opts.MaxOutputBytes = defaultMaxOutput
	}
	return opts
}

// locate returns the ast-grep binary to run.
func locate(bin string) (string, error) {
	if bin == "" {
		bin = "ast-grep"
	}
	return lookPath("ast-grep", bin)
}

// lookPath finds bin, calling it tool in the error.
func lookPath(tool, bin string) (string, error) {
	path, err := exec.LookPath(bin)
	if err != nil {
		return "", fmt.Errorf("find %s: %w", tool, err)
	}
	return path, nil
}

// checkVersion fails unless the binary reports exactly Version.
func checkVersion(ctx context.Context, bin, dir string, opts Options) error {
	out, err := run(ctx, bin, dir, opts.Timeout, smallLimit, "--version")
	if err != nil {
		return err
	}
	got := strings.TrimSpace(string(out))
	if got != "ast-grep "+Version {
		return fmt.Errorf("%w: %s reports %q, want %q", ErrVersion, bin, got, "ast-grep "+Version)
	}
	return nil
}

// writeFiles writes each file under dir at its repository path and returns
// the files by path. A path that would land outside dir or a file over limit
// bytes is an error.
func writeFiles(dir string, files []File, limit int) (map[string]File, error) {
	byPath := make(map[string]File, len(files))
	for _, f := range files {
		name := filepath.FromSlash(f.Path)
		if !filepath.IsLocal(name) {
			return nil, fmt.Errorf("scan %q: not a relative path inside the repository", f.Path)
		}
		if _, dup := byPath[f.Path]; dup {
			return nil, fmt.Errorf("scan %q: listed twice", f.Path)
		}
		if len(f.Content) > limit {
			return nil, fmt.Errorf("scan %q: %d bytes, over the %d-byte limit", f.Path, len(f.Content), limit)
		}
		full := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			return nil, err
		}
		if err := os.WriteFile(full, f.Content, 0o600); err != nil {
			return nil, err
		}
		byPath[f.Path] = f
	}
	return byPath, nil
}

// cappedBuffer keeps the first limit bytes written and notes whether more
// came, so a runaway process can't exhaust memory.
type cappedBuffer struct {
	buf   bytes.Buffer
	limit int
	over  bool
}

// Write always reports the whole of p written, so the process isn't cut off
// mid-run; run checks over afterwards.
func (c *cappedBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if room := c.limit - c.buf.Len(); n > room {
		c.over = true
		p = p[:max(room, 0)]
	}
	c.buf.Write(p)
	return n, nil
}

// smallLimit bounds how much of a scanner's stderr an error quotes, and its
// --version output.
const smallLimit = 4096

// run runs ast-grep in dir and returns its output.
func run(ctx context.Context, bin, dir string, timeout time.Duration, limit int, args ...string) ([]byte, error) {
	out, _, err := runTool(ctx, "ast-grep", bin, dir, timeout, limit, args...)
	return out, err
}

// runTool runs bin, called tool in errors, in dir with an empty environment.
// It returns what bin wrote to stdout and the start of what it wrote to
// stderr. A non-zero exit, a timeout or output past the cap is an error.
func runTool(ctx context.Context, tool, bin, dir string, timeout time.Duration, limit int, args ...string) (stdout []byte, stderr string, err error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...) //nolint:gosec // G204: bin is the configured scanner and args are built here, not taken from the repository
	cmd.Dir = dir
	cmd.Env = []string{}
	outBuf := &cappedBuffer{limit: limit}
	errBuf := &cappedBuffer{limit: smallLimit}
	cmd.Stdout, cmd.Stderr = outBuf, errBuf
	err = cmd.Run()
	stderr = strings.TrimSpace(errBuf.buf.String())
	if ctx.Err() != nil {
		return nil, stderr, fmt.Errorf("%s %s: timed out after %s", tool, args[0], timeout)
	}
	if err != nil {
		return nil, stderr, fmt.Errorf("%s %s: %w: %s", tool, args[0], err, stderr)
	}
	if outBuf.over {
		return nil, stderr, fmt.Errorf("%s %s: output over %d bytes", tool, args[0], limit)
	}
	return outBuf.buf.Bytes(), stderr, nil
}

// match is the part of one ast-grep JSON match the package reads. Lines are
// 0-based; byte offsets are a half-open range into the file.
type match struct {
	RuleID  string `json:"ruleId"`
	File    string `json:"file"`
	Message string `json:"message"`
	Text    string `json:"text"`
	Range   struct {
		ByteOffset struct {
			Start int `json:"start"`
			End   int `json:"end"`
		} `json:"byteOffset"`
		Start struct {
			Line int `json:"line"`
		} `json:"start"`
		End struct {
			Line int `json:"line"`
		} `json:"end"`
	} `json:"range"`

	// path is File as a repository path, and trigger the matched rule's.
	path, trigger string
}

// decode reads ast-grep's --json=stream output. A match for a rule or file
// that wasn't passed is an error, since the output can't then be trusted.
func decode(out []byte, pack Pack, files map[string]File) ([]match, error) {
	triggers := make(map[string]string, len(pack.Rules))
	for _, r := range pack.Rules {
		triggers[r.ID] = r.Trigger
	}
	var matches []match
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(nil, len(out)+1)
	for sc.Scan() {
		if len(bytes.TrimSpace(sc.Bytes())) == 0 {
			continue
		}
		var m match
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			return nil, fmt.Errorf("read ast-grep output: %w", err)
		}
		trigger, ok := triggers[m.RuleID]
		if !ok {
			return nil, fmt.Errorf("ast-grep reported unknown rule %q", m.RuleID)
		}
		m.path, m.trigger = filepath.ToSlash(filepath.Clean(m.File)), trigger
		if _, ok := files[m.path]; !ok {
			return nil, fmt.Errorf("ast-grep reported unknown file %q", m.File)
		}
		matches = append(matches, m)
	}
	return matches, nil
}

// firstAdded returns the first added line from first to last, inclusive.
// added is in ascending order, as the change set lists hunks.
func firstAdded(added []int, first, last int) (int, bool) {
	for _, line := range added {
		if line >= first && line <= last {
			return line, true
		}
	}
	return 0, false
}

func compare(a, b Finding) int {
	if c := strings.Compare(a.Path, b.Path); c != 0 {
		return c
	}
	if a.Line != b.Line {
		return a.Line - b.Line
	}
	return strings.Compare(a.Rule, b.Rule)
}
