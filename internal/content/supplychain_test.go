package content

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// manifestChanges pairs the fixtures under testdata/g8/base and head into
// changes, by path without the .fixture suffix.
func manifestChanges(t *testing.T) []Change {
	t.Helper()
	read := func(side string) map[string][]byte {
		out := map[string][]byte{}
		root := filepath.Join("testdata", "g8", side)
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(root, p)
			out[strings.TrimSuffix(filepath.ToSlash(rel), ".fixture")] = data
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	base, head := read("base"), read("head")
	var changes []Change
	for p, h := range head {
		changes = append(changes, Change{Path: p, Base: base[p], Head: h})
	}
	return changes
}

type g8hit struct {
	path, rule string
	line       int
	message    string
}

func TestSupplyChain(t *testing.T) {
	found, err := SupplyChain(manifestChanges(t))
	if err != nil {
		t.Fatal(err)
	}
	var got []g8hit
	for _, f := range found {
		got = append(got, g8hit{f.Path, f.Trigger, f.Line, f.Message})
	}
	want := []g8hit{
		{"go.mod", "G8.new-dependency", 8, "new direct dependency github.com/c/was-indirect"},
		{"go.mod", "G8.new-dependency", 9, "new direct dependency github.com/d/new"},
		{"go.mod", "G8.new-dependency", 13, "new direct dependency github.com/f/single"},
		{"go.mod", "G8.new-dependency", 15, "new direct dependency github.com/g/tool"},
		{"go.mod", "G8.registry-config", 20, "replace github.com/b/bumped => ../bumped"},
		{"newpkg/package.json", "G8.install-hooks", 1, "install hook install added or changed"},
		{"newpkg/package.json", "G8.new-dependency", 1, "new direct dependency express"},
		{"py/pyproject.toml", "G8.new-dependency", 3, "new direct dependency pydantic"},
		{"py/pyproject.toml", "G8.new-dependency", 6, "new direct dependency ruff"},
		{"py/pyproject.toml", "G8.new-dependency", 9, "new direct dependency mkdocs"},
		{"py/pyproject.toml", "G8.new-dependency", 12, "new direct dependency hatch-vcs"},
		{"py/pyproject.toml", "G8.new-dependency", 16, "new direct dependency rich"},
		{"py/pyproject.toml", "G8.new-dependency", 19, "new direct dependency hypothesis"},
		{"py/pyproject.toml", "G8.registry-config", 21, "tool.uv.index https://pypi.example.com/simple"},
		{"py/requirements.txt", "G8.new-dependency", 4, "new direct dependency flask-login"},
		{"py/requirements.txt", "G8.new-dependency", 5, "new direct dependency y-pkg"},
		{"py/requirements.txt", "G8.registry-config", 6, "--extra-index-url https://pypi.example.com/simple"},
		{"rust/Cargo.toml", "G8.new-dependency", 6, "new direct dependency tokio"},
		{"rust/Cargo.toml", "G8.new-dependency", 7, "new direct dependency internal"},
		{"rust/Cargo.toml", "G8.registry-config", 7, "internal from git https://git.example.com/internal.git"},
		{"rust/Cargo.toml", "G8.new-dependency", 10, "new direct dependency proptest"},
		{"rust/Cargo.toml", "G8.new-dependency", 12, "new direct dependency nix"},
		{"rust/Cargo.toml", "G8.registry-config", 15, "patch.crates-io serde"},
		{"svc/Dockerfile", "G8.base-image", 1, "base image golang:1.26"},
		{"web/package.json", "G8.install-hooks", 5, "install hook prepare added or changed"},
		{"web/package.json", "G8.install-hooks", 6, "install hook postinstall added or changed"},
		{"web/package.json", "G8.new-dependency", 11, "new direct dependency left-pad"},
		{"web/package.json", "G8.new-dependency", 17, "new direct dependency react-dom"},
		{"web/package.json", "G8.registry-config", 20, "publish registry https://npm.example.com/"},
	}
	if !reflect.DeepEqual(got, want) {
		for _, g := range got {
			t.Logf("%#v,", g)
		}
		t.Errorf("SupplyChain found %d, want %d", len(got), len(want))
	}
}

func TestSupplyChainSkipsDeletionsAndOtherFiles(t *testing.T) {
	got, err := SupplyChain([]Change{
		{Path: "go.mod", Base: []byte("module a\nrequire b v1\n")},
		{Path: "README.md", Head: []byte("require x v1")},
		{Path: "svc/app.dockerfile", Head: []byte("FROM alpine:3\nRUN apk add curl\n")},
		{Path: "Containerfile.prod", Head: []byte("# syntax=docker/dockerfile:1\nFROM --platform=linux/arm64\nfrom --platform=linux/arm64 debian:13 as base\nFROM base\n")},
		{Path: "requirements-dev.in", Head: []byte("-c constraints.txt\npytest  # tests\n\n")},
		{Path: "notes.txt", Head: []byte("left-pad\n")},
		{Path: "requirements.cfg", Head: []byte("left-pad\n")},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []g8hit{
		{"Containerfile.prod", "G8.base-image", 3, "base image debian:13"},
		{"requirements-dev.in", "G8.new-dependency", 2, "new direct dependency pytest"},
		{"svc/app.dockerfile", "G8.base-image", 1, "base image alpine:3"},
	}
	var hits []g8hit
	for _, f := range got {
		hits = append(hits, g8hit{f.Path, f.Trigger, f.Line, f.Message})
	}
	if !reflect.DeepEqual(hits, want) {
		t.Fatalf("SupplyChain = %#v, want %#v", hits, want)
	}
}

func TestSupplyChainFailsOnABadManifest(t *testing.T) {
	cases := map[string]Change{
		"head json":       {Path: "package.json", Head: []byte("{")},
		"base json":       {Path: "package.json", Base: []byte("{"), Head: []byte("{}")},
		"deps not a map":  {Path: "package.json", Head: []byte(`{"dependencies": ["a"]}`)},
		"scripts not map": {Path: "package.json", Head: []byte(`{"scripts": 1}`)},
		"pyproject":       {Path: "pyproject.toml", Head: []byte("[project")},
		"cargo":           {Path: "Cargo.toml", Head: []byte("x = ")},
		"long go.mod":     {Path: "go.mod", Head: []byte(strings.Repeat("x", 70000))},
		"long dockerfile": {Path: "Dockerfile", Head: []byte(strings.Repeat("x", 70000))},
		"long reqs":       {Path: "requirements.txt", Head: []byte(strings.Repeat("x", 70000))},
	}
	for name, c := range cases {
		if _, err := SupplyChain([]Change{c}); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestRequirementName(t *testing.T) {
	for req, want := range map[string][2]string{
		"Flask_Login[x]>=1":                {"flask-login", "Flask_Login"},
		"pkg @ https://example.com/p.whl":  {"pkg", "pkg"},
		"https://example.com/p.whl":        {"https://example.com/p.whl", "https://example.com/p.whl"},
		"git+https://x/y.git#egg=Some.Pkg": {"some-pkg", "Some.Pkg"},
		"  zope.interface==5":              {"zope-interface", "zope.interface"},
		"[odd]":                            {"[odd]", "[odd]"},
	} {
		if name, written := requirementName(req); name != want[0] || written != want[1] {
			t.Errorf("requirementName(%q) = %q, %q; want %q", req, name, written, want)
		}
	}
}

func TestLineOfFallsBack(t *testing.T) {
	content := []byte("a\n\"b\"\nb c\n")
	if lineOf(content, "b") != 2 || lineOf(content, "c") != 3 || lineOf(content, "zz") != 1 {
		t.Fatal("lineOf")
	}
	if describe(map[string]any{"path": "../x"}) != "map[path:../x]" || describe([]any{"https://a", map[string]any{"u": "https://b"}}) != "https://a, https://b" {
		t.Fatal("describe")
	}
	if !IsManifest("a/Dockerfile.dev") || IsManifest("a/docker-compose.yml") {
		t.Fatal("IsManifest")
	}
}
