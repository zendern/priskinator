package content

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Version is the ast-grep release the rule packs are written and tested for.
// Scan refuses any other version, because a rule can match differently from
// one release to the next (ADR 0026). mise.toml pins the same version.
const Version = "0.51.4"

// languages maps each ast-grep language a rule may use to the file
// extensions ast-grep reads as that language. Scan only reads files whose
// extension some rule's language claims.
var languages = map[string][]string{
	"bash":       {".bash", ".sh"},
	"go":         {".go"},
	"javascript": {".cjs", ".js", ".jsx", ".mjs"},
	"json":       {".json"},
	"python":     {".py", ".pyi"},
	"tsx":        {".tsx"},
	"typescript": {".cts", ".mts", ".ts"},
	"yaml":       {".yaml", ".yml"},
}

// severities are the ast-grep severities a rule may set. "error" is left out
// because ast-grep exits non-zero when an error-level rule matches, which
// Scan reads as a failed run.
var severities = []string{"", "hint", "info", "warning"}

// Rule is one ast-grep rule and the policy rule its matches fire.
type Rule struct {
	// ID is the ast-grep rule ID, unique across a pack.
	ID string
	// Trigger is the policy rule a match fires, from the rule's
	// metadata.trigger, such as G9.suppressions.
	Trigger string
	// Language is the ast-grep language, lower case.
	Language string
	// OnRemoval is set by metadata.fires_on: removal. Such a rule matches
	// something protective, such as an auth guard, and fires when a change
	// removes more of its matches from a file than it adds (ScanRemovals).
	// Scan leaves it out.
	OnRemoval bool
	// doc is the rule as YAML, passed to ast-grep as given.
	doc string
}

// Pack is a set of rules that run together.
type Pack struct {
	Rules []Rule
}

type header struct {
	ID       string `yaml:"id"`
	Language string `yaml:"language"`
	Severity string `yaml:"severity"`
	Metadata struct {
		Trigger string `yaml:"trigger"`
		FiresOn string `yaml:"fires_on"`
	} `yaml:"metadata"`
}

// ParsePack reads ast-grep rules from YAML documents separated by "---".
// Each rule needs an id, a language Scan supports and metadata.trigger naming
// the policy rule it fires; any severity but "error" is allowed, and
// metadata.fires_on may be "removal" (Rule.OnRemoval). The rest of
// the rule is ast-grep's to check when Scan runs it.
func ParsePack(data []byte) (Pack, error) {
	var p Pack
	dec := yaml.NewDecoder(bytes.NewReader(data))
	for i := 0; ; i++ {
		var node yaml.Node
		err := dec.Decode(&node)
		if errors.Is(err, io.EOF) {
			return p, nil
		}
		if err != nil {
			return Pack{}, fmt.Errorf("rule %d: %w", i, err)
		}
		r, err := parseRule(&node)
		if err != nil {
			return Pack{}, fmt.Errorf("rule %d: %w", i, err)
		}
		if err := p.add(r); err != nil {
			return Pack{}, err
		}
	}
}

func parseRule(node *yaml.Node) (Rule, error) {
	var h header
	if err := node.Decode(&h); err != nil {
		return Rule{}, err
	}
	lang := strings.ToLower(h.Language)
	if h.ID == "" {
		return Rule{}, errors.New("id is required")
	}
	if _, ok := languages[lang]; !ok {
		return Rule{}, fmt.Errorf("%s: unsupported language %q", h.ID, h.Language)
	}
	if h.Metadata.Trigger == "" {
		return Rule{}, fmt.Errorf("%s: metadata.trigger is required", h.ID)
	}
	if !slices.Contains(severities, h.Severity) {
		return Rule{}, fmt.Errorf("%s: severity %q not allowed (want hint, info or warning)", h.ID, h.Severity)
	}
	if h.Metadata.FiresOn != "" && h.Metadata.FiresOn != "removal" {
		return Rule{}, fmt.Errorf("%s: metadata.fires_on %q not allowed (want removal or nothing)", h.ID, h.Metadata.FiresOn)
	}
	doc, err := yaml.Marshal(node)
	if err != nil {
		return Rule{}, fmt.Errorf("%s: %w", h.ID, err)
	}
	return Rule{ID: h.ID, Trigger: h.Metadata.Trigger, Language: lang, OnRemoval: h.Metadata.FiresOn == "removal", doc: string(doc)}, nil
}

func (p *Pack) add(r Rule) error {
	if slices.ContainsFunc(p.Rules, func(have Rule) bool { return have.ID == r.ID }) {
		return fmt.Errorf("duplicate rule id %q", r.ID)
	}
	p.Rules = append(p.Rules, r)
	return nil
}

//go:embed rules
var shipped embed.FS

// Default returns the rule packs shipped with priskinator: every rules/*.yml
// file, in name order, as one pack.
func Default() (Pack, error) {
	return loadDir(shipped, "rules")
}

func loadDir(fsys fs.FS, dir string) (Pack, error) {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return Pack{}, err
	}
	var all Pack
	for _, e := range entries {
		if e.IsDir() || path.Ext(e.Name()) != ".yml" {
			continue
		}
		data, err := fs.ReadFile(fsys, path.Join(dir, e.Name()))
		if err != nil {
			return Pack{}, err
		}
		p, err := ParsePack(data)
		if err != nil {
			return Pack{}, fmt.Errorf("%s: %w", e.Name(), err)
		}
		for _, r := range p.Rules {
			if err := all.add(r); err != nil {
				return Pack{}, fmt.Errorf("%s: %w", e.Name(), err)
			}
		}
	}
	return all, nil
}

// Select returns the rules whose trigger keep accepts, such as the rules
// whose policy rule is enabled.
func (p Pack) Select(keep func(trigger string) bool) Pack {
	var out Pack
	for _, r := range p.Rules {
		if keep(r.Trigger) {
			out.Rules = append(out.Rules, r)
		}
	}
	return out
}

// Removals returns the rules that fire on removal, and Additions the rest.
func (p Pack) Removals() Pack { return p.where(true) }

// Additions returns the rules that fire on added lines.
func (p Pack) Additions() Pack { return p.where(false) }

func (p Pack) where(onRemoval bool) Pack {
	var out Pack
	for _, r := range p.Rules {
		if r.OnRemoval == onRemoval {
			out.Rules = append(out.Rules, r)
		}
	}
	return out
}

// Triggers returns, sorted, the policy rules the pack's rules fire: the rules
// a scan with this pack checks.
func (p Pack) Triggers() []string {
	var out []string
	for _, r := range p.Rules {
		if !slices.Contains(out, r.Trigger) {
			out = append(out, r.Trigger)
		}
	}
	slices.Sort(out)
	return out
}

// Wants reports whether some rule's language reads the file at name, judged
// by its extension as ast-grep does.
func (p Pack) Wants(name string) bool {
	ext := path.Ext(name)
	for _, r := range p.Rules {
		if slices.Contains(languages[r.Language], ext) {
			return true
		}
	}
	return false
}

// inline joins the rules into one --inline-rules argument.
func (p Pack) inline() string {
	docs := make([]string, len(p.Rules))
	for i, r := range p.Rules {
		docs[i] = r.doc
	}
	return strings.Join(docs, "---\n")
}
