package content

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

// Policy rules the supply-chain checks fire (ADR 0006 G8, ADR 0036).
const (
	RuleNewDependency  = "G8.new-dependency"
	RuleInstallHooks   = "G8.install-hooks"
	RuleBaseImage      = "G8.base-image"
	RuleRegistryConfig = "G8.registry-config"
)

// SupplyChainRules are the policy rules SupplyChain checks.
var SupplyChainRules = []string{RuleBaseImage, RuleInstallHooks, RuleNewDependency, RuleRegistryConfig}

// manifest is what the supply-chain checks read from one manifest.
type manifest struct {
	// deps are the direct dependencies, by normalised name, with the name as
	// the manifest spells it, to find its line by.
	deps map[string]string
	// hooks are install-time scripts by name, with their commands.
	hooks map[string]string
	// images are container base images, in order.
	images []string
	// registries are registry, index and replacement settings.
	registries []setting
}

// setting is one registry, index or replacement setting: what to say about
// it, which also tells settings apart, and text to find its line by.
type setting struct{ say, find string }

// manifestKind returns the parser for a manifest file name, or nil.
func manifestKind(name string) func([]byte) (manifest, error) {
	base := path.Base(name)
	lower := strings.ToLower(base)
	switch base {
	case "go.mod":
		return parseGoMod
	case "package.json":
		return parsePackageJSON
	case "pyproject.toml":
		return parsePyproject
	case "Cargo.toml":
		return parseCargo
	}
	if strings.HasPrefix(lower, "requirements") && (strings.HasSuffix(lower, ".txt") || strings.HasSuffix(lower, ".in")) {
		return parseRequirements
	}
	if strings.HasPrefix(lower, "dockerfile") || strings.HasSuffix(lower, ".dockerfile") || strings.HasPrefix(lower, "containerfile") {
		return parseDockerfile
	}
	return nil
}

// IsManifest reports whether SupplyChain reads the file at name: a Go,
// npm, Python or Cargo manifest, a pip requirements file or a Dockerfile.
func IsManifest(name string) bool { return manifestKind(name) != nil }

// SupplyChain compares each manifest's base and head copies and returns a
// finding for each new direct dependency, new or changed install hook, new
// base image and new registry, index or replacement setting, at the head line
// that names it, sorted by path, line and rule. A change with no Base is a new
// file, and every dependency in it is new; a change with no Head is a deletion
// and has nothing new. Any manifest that can't be parsed is an error, since a
// check that couldn't run must not read as one that found nothing (ADR 0003).
func SupplyChain(changes []Change) ([]Finding, error) {
	var out []Finding
	for _, c := range changes {
		parse := manifestKind(c.Path)
		if parse == nil || c.Head == nil {
			continue
		}
		head, err := parse(c.Head)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", c.Path, err)
		}
		base := manifest{}
		if c.Base != nil {
			if base, err = parse(c.Base); err != nil {
				return nil, fmt.Errorf("read %s at the base: %w", c.Path, err)
			}
		}
		out = append(out, compareManifests(c.Path, c.Head, base, head)...)
	}
	slices.SortFunc(out, compare)
	return out, nil
}

func compareManifests(file string, content []byte, base, head manifest) []Finding {
	var out []Finding
	add := func(trigger, rule, find, message string) {
		out = append(out, Finding{Trigger: trigger, Rule: rule, Path: file, Line: lineOf(content, find), Message: message})
	}
	for _, d := range slices.Sorted(maps.Keys(head.deps)) {
		if _, ok := base.deps[d]; !ok {
			add(RuleNewDependency, "new-dependency", head.deps[d], "new direct dependency "+d)
		}
	}
	for _, h := range slices.Sorted(maps.Keys(head.hooks)) {
		if was, ok := base.hooks[h]; !ok || was != head.hooks[h] {
			add(RuleInstallHooks, "install-hook", h, "install hook "+h+" added or changed")
		}
	}
	for _, img := range head.images {
		if !slices.Contains(base.images, img) {
			add(RuleBaseImage, "base-image", img, "base image "+img)
		}
	}
	for _, r := range head.registries {
		if !slices.ContainsFunc(base.registries, func(b setting) bool { return b.say == r.say }) {
			add(RuleRegistryConfig, "registry-config", r.find, r.say)
		}
	}
	return slices.CompactFunc(out, func(a, b Finding) bool { return a == b })
}

// lineOf returns the first line of content that holds needle in quotes,
// else the first that holds it at all, else 1.
func lineOf(content []byte, needle string) int {
	lines := strings.Split(string(content), "\n")
	for _, want := range []string{`"` + needle + `"`, needle} {
		for i, line := range lines {
			if strings.Contains(line, want) {
				return i + 1
			}
		}
	}
	return 1
}

// parseGoMod reads go.mod: requires not marked // indirect, and replace
// directives (ADR 0006 counts replace as registry configuration).
func parseGoMod(data []byte) (manifest, error) {
	m := manifest{deps: map[string]string{}}
	block := ""
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line, comment, _ := strings.Cut(sc.Text(), "//")
		fields := strings.Fields(line)
		indirect := strings.TrimSpace(comment) == "indirect" || strings.HasPrefix(strings.TrimSpace(comment), "indirect;")
		if len(fields) == 0 {
			continue
		}
		if block != "" {
			if fields[0] == ")" {
				block = ""
				continue
			}
			fields = append([]string{block}, fields...)
		} else if len(fields) == 2 && fields[1] == "(" {
			block = fields[0]
			continue
		}
		switch fields[0] {
		case "require", "tool":
			if len(fields) >= 2 && !indirect {
				dep := strings.Trim(fields[1], `"`)
				m.deps[dep] = dep
			}
		case "replace":
			m.registries = append(m.registries, setting{say: "replace " + strings.Join(fields[1:], " "), find: strings.Join(fields[1:], " ")})
		}
	}
	return m, sc.Err()
}

// npmDepFields are the package.json fields that list direct dependencies.
var npmDepFields = []string{"dependencies", "devDependencies", "optionalDependencies", "peerDependencies"}

// npmHooks are the npm lifecycle scripts that run on install.
var npmHooks = []string{"preinstall", "install", "postinstall", "prepare", "preprepare", "postprepare"}

func parsePackageJSON(data []byte) (manifest, error) {
	var pkg struct {
		Scripts       map[string]string `json:"scripts"`
		PublishConfig struct {
			Registry string `json:"registry"`
		} `json:"publishConfig"`
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return manifest{}, err
	}
	if err := json.Unmarshal(data, &pkg); err != nil {
		return manifest{}, err
	}
	m := manifest{deps: map[string]string{}, hooks: map[string]string{}}
	for _, f := range npmDepFields {
		var deps map[string]string
		if raw, ok := fields[f]; ok {
			if err := json.Unmarshal(raw, &deps); err != nil {
				return manifest{}, fmt.Errorf("%s: %w", f, err)
			}
		}
		for name := range deps {
			m.deps[name] = name
		}
	}
	for _, h := range npmHooks {
		if cmd, ok := pkg.Scripts[h]; ok {
			m.hooks[h] = cmd
		}
	}
	if r := pkg.PublishConfig.Registry; r != "" {
		m.registries = append(m.registries, setting{say: "publish registry " + r, find: r})
	}
	return m, nil
}

// pep508Name matches the name at the start of a PEP 508 requirement.
var pep508Name = regexp.MustCompile(`^\s*([A-Za-z0-9][A-Za-z0-9._-]*)`)

var separators = regexp.MustCompile(`[-_.]+`)

// normalizeName applies PEP 503 normalisation: lower case, runs of -_. to -.
func normalizeName(name string) string {
	return strings.ToLower(separators.ReplaceAllString(name, "-"))
}

// requirementName returns the normalised name of a PEP 508 requirement and
// the name as written, or the whole requirement twice when it names no
// package, such as a bare URL.
func requirementName(req string) (name, written string) {
	req = strings.TrimSpace(req)
	if _, egg, ok := strings.Cut(req, "#egg="); ok {
		return normalizeName(egg), egg
	}
	if strings.Contains(req, "://") && !strings.Contains(req, " @ ") {
		return req, req
	}
	if m := pep508Name.FindStringSubmatch(req); m != nil {
		return normalizeName(m[1]), m[1]
	}
	return req, req
}

// addRequirement records a PEP 508 requirement in m.
func (m manifest) addRequirement(req string) {
	name, written := requirementName(req)
	m.deps[name] = written
}

// parseRequirements reads a pip requirements file: one requirement per
// line, with index options counted as registry settings.
func parseRequirements(data []byte) (manifest, error) {
	m := manifest{deps: map[string]string{}}
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line, _, _ := strings.Cut(sc.Text(), " #")
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "-") {
			opt := strings.Fields(strings.ReplaceAll(line, "=", " "))[0]
			if slices.Contains([]string{"-i", "--index-url", "--extra-index-url", "-f", "--find-links", "--trusted-host"}, opt) {
				m.registries = append(m.registries, setting{say: line, find: line})
			}
			continue
		}
		m.addRequirement(line)
	}
	return m, sc.Err()
}

func parsePyproject(data []byte) (manifest, error) {
	var doc map[string]any
	if _, err := toml.Decode(string(data), &doc); err != nil {
		return manifest{}, err
	}
	m := manifest{deps: map[string]string{}}
	reqs := func(v any) {
		for _, r := range asList(v) {
			if s, ok := r.(string); ok {
				m.addRequirement(s)
			}
		}
	}
	project := asTable(doc["project"])
	reqs(project["dependencies"])
	for _, group := range asTable(project["optional-dependencies"]) {
		reqs(group)
	}
	for _, group := range asTable(doc["dependency-groups"]) {
		reqs(group)
	}
	reqs(asTable(doc["build-system"])["requires"])
	tool := asTable(doc["tool"])
	poetry := asTable(tool["poetry"])
	keys := func(v any) {
		for name := range asTable(v) {
			if name != "python" {
				m.deps[normalizeName(name)] = name
			}
		}
	}
	keys(poetry["dependencies"])
	keys(poetry["dev-dependencies"])
	for _, group := range asTable(poetry["group"]) {
		keys(asTable(group)["dependencies"])
	}
	for _, src := range []struct {
		table map[string]any
		key   string
		find  string
	}{
		{asTable(tool["uv"]), "index", "[[tool.uv.index]]"},
		{asTable(tool["uv"]), "index-url", "index-url"},
		{asTable(tool["uv"]), "extra-index-url", "extra-index-url"},
		{asTable(tool["uv"]), "find-links", "find-links"},
		{asTable(tool["uv"]), "sources", "[tool.uv.sources]"},
		{poetry, "source", "[[tool.poetry.source]]"},
		{asTable(tool["pdm"]), "source", "[[tool.pdm.source]]"},
	} {
		if v, ok := src.table[src.key]; ok {
			m.registries = append(m.registries, setting{say: strings.Trim(src.find, "[]") + " " + describe(v), find: src.find})
		}
	}
	return m, nil
}

// cargoDepTables are the Cargo.toml tables that list dependencies.
var cargoDepTables = []string{"dependencies", "dev-dependencies", "build-dependencies"}

func parseCargo(data []byte) (manifest, error) {
	var doc map[string]any
	if _, err := toml.Decode(string(data), &doc); err != nil {
		return manifest{}, err
	}
	m := manifest{deps: map[string]string{}}
	deps := func(t map[string]any) {
		for _, table := range cargoDepTables {
			for name, spec := range asTable(t[table]) {
				m.deps[name] = name
				for _, from := range []string{"registry", "git"} {
					if v, ok := asTable(spec)[from]; ok {
						m.registries = append(m.registries, setting{say: name + " from " + from + " " + describe(v), find: name})
					}
				}
			}
		}
	}
	deps(doc)
	deps(asTable(doc["workspace"]))
	for _, target := range asTable(doc["target"]) {
		deps(asTable(target))
	}
	for _, src := range slices.Sorted(maps.Keys(asTable(doc["patch"]))) {
		patched := strings.Join(slices.Sorted(maps.Keys(asTable(asTable(doc["patch"])[src]))), ", ")
		m.registries = append(m.registries, setting{say: "patch." + src + " " + patched, find: "[patch." + src})
	}
	return m, nil
}

// describe writes a TOML value for a message: the URLs in it, or else the
// value itself.
func describe(v any) string {
	var urls []string
	var walk func(any)
	walk = func(v any) {
		if s, ok := v.(string); ok && strings.Contains(s, "://") {
			urls = append(urls, s)
		}
		for _, e := range asList(v) {
			walk(e)
		}
		if tables, ok := v.([]map[string]any); ok {
			for _, t := range tables {
				walk(t)
			}
		}
		for _, k := range slices.Sorted(maps.Keys(asTable(v))) {
			walk(asTable(v)[k])
		}
	}
	walk(v)
	if len(urls) == 0 {
		return fmt.Sprint(v)
	}
	return strings.Join(urls, ", ")
}

func asTable(v any) map[string]any {
	t, _ := v.(map[string]any)
	return t
}

func asList(v any) []any {
	l, _ := v.([]any)
	return l
}

// parseDockerfile reads the images FROM lines name, leaving out scratch and
// earlier build stages.
func parseDockerfile(data []byte) (manifest, error) {
	var m manifest
	var stages []string
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 || !strings.EqualFold(fields[0], "FROM") {
			continue
		}
		args := slices.DeleteFunc(fields[1:], func(f string) bool { return strings.HasPrefix(f, "--") })
		if len(args) == 0 {
			continue
		}
		img := args[0]
		if img != "scratch" && !slices.Contains(stages, strings.ToLower(img)) {
			m.images = append(m.images, img)
		}
		if len(args) >= 3 && strings.EqualFold(args[1], "AS") {
			stages = append(stages, strings.ToLower(args[2]))
		}
	}
	return m, sc.Err()
}
