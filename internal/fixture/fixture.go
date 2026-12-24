// Package fixture loads golden fixtures and compares evaluation results against them.
// Unit tests and `priskinator test` share this harness (ADR 0010).
package fixture

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// File change statuses, matching git's diff statuses.
const (
	StatusAdded       = "added"
	StatusModified    = "modified"
	StatusDeleted     = "deleted"
	StatusRenamed     = "renamed"
	StatusCopied      = "copied"
	StatusTypeChanged = "type_changed"
)

var (
	validStatuses     = []string{StatusAdded, StatusModified, StatusDeleted, StatusRenamed, StatusCopied, StatusTypeChanged}
	validRisks        = []string{"low", "medium", "high"}
	validHumanReviews = []string{"required", "optional"}
)

// Fixture is one synthetic pull request and the verdict expected for it.
type Fixture struct {
	Name        string         `yaml:"name"`
	Description string         `yaml:"description"`
	Change      Change         `yaml:"change"`
	PR          PR             `yaml:"pr"`
	Policy      map[string]any `yaml:"policy"`
	// Content is what the content rules found, given as data the way the
	// engine passes it to the verdict (ADR 0026), so verdict fixtures need no
	// ast-grep.
	Content Content `yaml:"content"`
	Expect  Expect  `yaml:"expect"`

	// Path is the file the fixture was loaded from.
	Path string `yaml:"-"`
}

type Change struct {
	Files []File `yaml:"files"`
}

type File struct {
	Path    string `yaml:"path"`
	OldPath string `yaml:"old_path"`
	Status  string `yaml:"status"`
	OldMode string `yaml:"old_mode"`
	NewMode string `yaml:"new_mode"`
	Binary  bool   `yaml:"binary"`
	LFS     bool   `yaml:"lfs"`
	Size    int64  `yaml:"size"`
	Hunks   []Hunk `yaml:"hunks"`
	// CommentOnly marks a file whose change only edits inert comments, as the
	// engine would find it (ADR 0027).
	CommentOnly bool `yaml:"comment_only"`
	// Test marks a file the engine identifies as a test (ADR 0028).
	Test bool `yaml:"test"`
	// Added and Removed are counts of placeholder lines on top of Hunks, for
	// fixtures that only care how big a change is.
	Added   int `yaml:"added"`
	Removed int `yaml:"removed"`
}

type Hunk struct {
	Added   []string `yaml:"added"`
	Removed []string `yaml:"removed"`
}

// Content is a content-rule result: the rules checked and what they found.
type Content struct {
	Covered  []string  `yaml:"covered"`
	Findings []Finding `yaml:"findings"`
}

// Finding is one content-rule match on an added line.
type Finding struct {
	Rule   string `yaml:"rule"`
	Path   string `yaml:"path"`
	Line   int    `yaml:"line"`
	Detail string `yaml:"detail"`
}

type PR struct {
	Title  string   `yaml:"title"`
	Body   string   `yaml:"body"`
	Author Author   `yaml:"author"`
	Labels []string `yaml:"labels"`
}

type Author struct {
	Login string `yaml:"login"`
	Type  string `yaml:"type"`
}

// Expect lists what must hold for the evaluation result. Unset fields are not
// checked, and Triggers and Reviewers must be present but need not be exhaustive,
// so fixtures stay stable as rules are added.
type Expect struct {
	Risk           string   `yaml:"risk"`
	HumanReview    string   `yaml:"human_review"`
	Triggers       []string `yaml:"triggers"`
	TriggersAbsent []string `yaml:"triggers_absent"`
	Reviewers      []string `yaml:"reviewers"`
	// Points maps scoring factor names to the points expected for each.
	Points map[string]int `yaml:"points"`
}

// Result is the part of an evaluation that fixtures assert on.
type Result struct {
	Risk        string
	HumanReview string
	Triggers    []string
	Reviewers   []string
	Points      map[string]int
}

// Load reads every *.yaml and *.yml file in dir, in name order, rejecting unknown
// fields and invalid values.
func Load(dir string) ([]Fixture, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read fixture dir: %w", err)
	}
	var names []string
	for _, e := range entries {
		ext := filepath.Ext(e.Name())
		if !e.IsDir() && (ext == ".yaml" || ext == ".yml") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	fixtures := make([]Fixture, 0, len(names))
	for _, name := range names {
		path := filepath.Join(dir, name)
		f, err := loadFile(path)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		fixtures = append(fixtures, f)
	}
	return fixtures, nil
}

func loadFile(path string) (Fixture, error) {
	data, err := os.ReadFile(path) //nolint:gosec // fixture paths come from a directory listing chosen by the caller
	if err != nil {
		return Fixture{}, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var f Fixture
	if err := dec.Decode(&f); err != nil && !errors.Is(err, io.EOF) {
		return Fixture{}, err
	}
	f.Path = path
	return f, validate(f)
}

func validate(f Fixture) error {
	if f.Name == "" {
		return errors.New("name is required")
	}
	for i, file := range f.Change.Files {
		if file.Path == "" {
			return fmt.Errorf("change.files[%d]: path is required", i)
		}
		if file.Status != "" && !slices.Contains(validStatuses, file.Status) {
			return fmt.Errorf("change.files[%d]: invalid status %q (want one of %s)", i, file.Status, strings.Join(validStatuses, ", "))
		}
		if (file.Status == StatusRenamed || file.Status == StatusCopied) && file.OldPath == "" {
			return fmt.Errorf("change.files[%d]: old_path is required for status %q", i, file.Status)
		}
		if file.Added < 0 || file.Removed < 0 {
			return fmt.Errorf("change.files[%d]: added and removed must not be negative", i)
		}
	}
	for i, fd := range f.Content.Findings {
		if fd.Rule == "" || fd.Path == "" || fd.Line < 1 {
			return fmt.Errorf("content.findings[%d]: rule, path and a line of at least 1 are required", i)
		}
	}
	e := f.Expect
	if e.Risk != "" && !slices.Contains(validRisks, e.Risk) {
		return fmt.Errorf("invalid expect.risk %q (want one of %s)", e.Risk, strings.Join(validRisks, ", "))
	}
	if e.HumanReview != "" && !slices.Contains(validHumanReviews, e.HumanReview) {
		return fmt.Errorf("invalid expect.human_review %q (want one of %s)", e.HumanReview, strings.Join(validHumanReviews, ", "))
	}
	if e.Risk == "" && e.HumanReview == "" && len(e.Triggers) == 0 && len(e.TriggersAbsent) == 0 && len(e.Reviewers) == 0 && len(e.Points) == 0 {
		return errors.New("expect must set at least one field")
	}
	return nil
}

// Compare returns one message per expectation the result does not meet.
func Compare(exp Expect, got Result) []string {
	var diffs []string
	if exp.Risk != "" && got.Risk != exp.Risk {
		diffs = append(diffs, fmt.Sprintf("risk: got %q, want %q", got.Risk, exp.Risk))
	}
	if exp.HumanReview != "" && got.HumanReview != exp.HumanReview {
		diffs = append(diffs, fmt.Sprintf("human_review: got %q, want %q", got.HumanReview, exp.HumanReview))
	}
	for _, t := range exp.Triggers {
		if !slices.Contains(got.Triggers, t) {
			diffs = append(diffs, fmt.Sprintf("missing trigger %q", t))
		}
	}
	for _, t := range exp.TriggersAbsent {
		if slices.Contains(got.Triggers, t) {
			diffs = append(diffs, fmt.Sprintf("unexpected trigger %q", t))
		}
	}
	for _, r := range exp.Reviewers {
		if !slices.Contains(got.Reviewers, r) {
			diffs = append(diffs, fmt.Sprintf("missing reviewer %q", r))
		}
	}
	factors := make([]string, 0, len(exp.Points))
	for name := range exp.Points {
		factors = append(factors, name)
	}
	sort.Strings(factors)
	for _, name := range factors {
		got, ok := got.Points[name]
		if !ok {
			diffs = append(diffs, fmt.Sprintf("points[%s]: missing, want %d", name, exp.Points[name]))
			continue
		}
		if got != exp.Points[name] {
			diffs = append(diffs, fmt.Sprintf("points[%s]: got %d, want %d", name, got, exp.Points[name]))
		}
	}
	return diffs
}

// Run loads the fixtures in dir and checks eval against each one as a subtest.
func Run(t *testing.T, dir string, eval func(Fixture) (Result, error)) {
	t.Helper()
	for _, f := range mustLoad(t, dir) {
		t.Run(f.Name, func(t *testing.T) { check(t, f, eval) })
	}
}

func mustLoad(t testing.TB, dir string) []Fixture {
	t.Helper()
	fixtures, err := Load(dir)
	if err != nil {
		t.Fatalf("load fixtures: %v", err)
	}
	return fixtures
}

// check evaluates one fixture and reports every unmet expectation.
func check(t testing.TB, f Fixture, eval func(Fixture) (Result, error)) {
	t.Helper()
	got, err := eval(f)
	if err != nil {
		t.Fatalf("%s: evaluate: %v", f.Path, err)
	}
	for _, d := range Compare(f.Expect, got) {
		t.Errorf("%s: %s", f.Path, d)
	}
}
