package project

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/lewlazarus/asyncapi-playground/internal/diag"
)

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "asyncapi-gen.yaml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func codes(ds []diag.Diagnostic) []string {
	var out []string
	for _, d := range ds {
		out = append(out, d.Code)
	}
	return out
}

func wantCodes(t *testing.T, ds []diag.Diagnostic, want ...string) {
	t.Helper()
	got := codes(ds)
	if len(got) != len(want) {
		t.Fatalf("codes = %v, want %v (%v)", got, want, ds)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("codes = %v, want %v (%v)", got, want, ds)
		}
	}
}

func TestProject_IN05_GoldenDocumentPaths(t *testing.T) {
	for name, want := range map[string][]string{
		"basic-pubsub":  {"users", "billing"},
		"request-reply": {"users"},
		"address-refs":  {"orders"},
	} {
		t.Run(name, func(t *testing.T) {
			dir, _ := filepath.Abs(filepath.Join("..", "..", "testdata", "projects", name))
			p, ds := Load(Options{ConfigPath: filepath.Join(dir, "asyncapi-gen.yaml")})
			wantCodes(t, ds)
			if len(p.Services) != len(want) {
				t.Fatalf("services = %v", p.Services)
			}
			for i, s := range p.Services {
				if s.Name != want[i] {
					t.Errorf("service %d = %s, want %s", i, s.Name, want[i])
				}
				if _, err := os.Stat(s.DocPath); err != nil {
					t.Errorf("document path %s: %v", s.DocPath, err)
				}
				if got := p.Rel(s.DocPath); got != "docs/asyncapi/"+s.Name+".yaml" {
					t.Errorf("rel = %s", got)
				}
			}
		})
	}
}

func TestProject_IN02_UnknownKeysIgnored(t *testing.T) {
	path := writeConfig(t, `
version: 1
future: {anything: [1, 2]}
defaults: {servers: {x: {host: h, protocol: nats}}}
services:
  - name: a
    packages: ["./..."]
    newKey: true
`)
	p, ds := Load(Options{ConfigPath: path})
	wantCodes(t, ds)
	if len(p.Services) != 1 {
		t.Fatalf("services = %v", p.Services)
	}
}

func TestProject_IN04_IN05_OutputRules(t *testing.T) {
	path := writeConfig(t, `
version: 1
output: {dir: out/specs, format: json}
services:
  - name: a
  - name: b
    output: custom/b.yaml
`)
	dir := filepath.Dir(path)
	p, ds := Load(Options{ConfigPath: path})
	wantCodes(t, ds)
	if got := p.Services[0].DocPath; got != filepath.Join(dir, "out", "specs", "a.json") {
		t.Errorf("a = %s", got)
	}
	if got := p.Services[1].DocPath; got != filepath.Join(dir, "custom", "b.yaml") {
		t.Errorf("b = %s", got)
	}
}

func TestProject_IN06_OutDirOverride(t *testing.T) {
	path := writeConfig(t, `
version: 1
services:
  - name: a
  - name: b
    output: explicit/b.yaml
`)
	override := t.TempDir()
	p, _ := Load(Options{ConfigPath: path, OutDir: override})
	if got := p.Services[0].DocPath; got != filepath.Join(override, "a.yaml") {
		t.Errorf("a = %s", got)
	}
	if got := p.Services[1].DocPath; got != filepath.Join(filepath.Dir(path), "explicit", "b.yaml") {
		t.Errorf("b = %s, explicit output must win", got)
	}
}

func TestProject_IN07_ServiceFilter(t *testing.T) {
	path := writeConfig(t, "version: 1\nservices: [{name: a}, {name: b}, {name: c}]\n")
	p, ds := Load(Options{ConfigPath: path, Services: []string{"c", "a"}})
	wantCodes(t, ds)
	if len(p.Services) != 2 || p.Services[0].Name != "a" || p.Services[1].Name != "c" {
		t.Fatalf("services = %v, want config order a, c", p.Services)
	}
}

func TestProject_PG1005_UnknownService(t *testing.T) {
	path := writeConfig(t, "version: 1\nservices: [{name: a}]\n")
	p, ds := Load(Options{ConfigPath: path, Services: []string{"a", "nope"}})
	wantCodes(t, ds, diag.UnknownService)
	if p == nil || len(p.Services) != 1 {
		t.Fatal("known services must still load")
	}
	if _, ds := Load(Options{ConfigPath: path, Services: []string{"nope"}}); len(ds) != 1 {
		t.Fatalf("ds = %v", ds)
	}
}

func TestProject_PG1001_ConfigNotFound(t *testing.T) {
	p, ds := Load(Options{ConfigPath: filepath.Join(t.TempDir(), "asyncapi-gen.yaml")})
	wantCodes(t, ds, diag.ConfigNotFound)
	if p != nil || ds[0].Hint == "" {
		t.Errorf("p = %v, hint = %q", p, ds[0].Hint)
	}
}

func TestProject_PG1002_ConfigInvalid(t *testing.T) {
	for name, content := range map[string]string{
		"syntax":      "version: 1\nservices: [\n",
		"wrong type":  "version: 1\nservices: {name: a}\n",
		"no services": "version: 1\nservices: []\n",
		"no name":     "version: 1\nservices: [{output: x.yaml}]\n",
		"bad format":  "version: 1\noutput: {format: xml}\nservices: [{name: a}]\n",
	} {
		t.Run(name, func(t *testing.T) {
			p, ds := Load(Options{ConfigPath: writeConfig(t, content)})
			wantCodes(t, ds, diag.ConfigInvalid)
			if p != nil {
				t.Error("want nil project")
			}
		})
	}
}

func TestProject_PG1003_ConfigVersion(t *testing.T) {
	for name, content := range map[string]string{
		"missing": "services: [{name: a}]\n",
		"wrong":   "version: 2\nservices: [{name: a}]\n",
	} {
		t.Run(name, func(t *testing.T) {
			p, ds := Load(Options{ConfigPath: writeConfig(t, content)})
			wantCodes(t, ds, diag.ConfigVersion)
			if p != nil {
				t.Error("want nil project")
			}
		})
	}
}
