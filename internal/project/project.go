// Package project reads an asyncapi-gen.yaml leniently to find the services and
// the paths of their generated AsyncAPI documents.
package project

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/lewlazarus/asyncapi-playground/internal/diag"
)

// DefaultConfig is the config file name looked up in the working directory.
const DefaultConfig = "asyncapi-gen.yaml"

// SupportedVersion is the asyncapi-gen config version this tool understands.
const SupportedVersion = 1

// Options selects the config and narrows what is loaded.
type Options struct {
	// ConfigPath is the config file; empty means DefaultConfig.
	ConfigPath string
	// OutDir replaces output.dir for services without an explicit output.
	// A relative OutDir is resolved against the working directory.
	OutDir string
	// Services limits loading to these names; empty means all.
	Services []string
}

// Project is the part of the config the playground uses.
type Project struct {
	// ConfigPath is the absolute config path.
	ConfigPath string
	// Dir is the config file's directory; relative paths resolve against it.
	Dir      string
	Services []Service
}

// Service is one configured service and where its document is.
type Service struct {
	Name string
	// DocPath is the absolute document path.
	DocPath string
}

// Rel returns path relative to the project directory with / separators, or
// the path unchanged when it is outside the directory.
func (p *Project) Rel(path string) string {
	rel, err := filepath.Rel(p.Dir, path)
	if err != nil || strings.HasPrefix(rel, "..") {
		return filepath.ToSlash(path)
	}
	return filepath.ToSlash(rel)
}

type config struct {
	Version *int `yaml:"version"`
	Output  struct {
		Dir    string `yaml:"dir"`
		Format string `yaml:"format"`
	} `yaml:"output"`
	Services []struct {
		Name   string `yaml:"name"`
		Output string `yaml:"output"`
	} `yaml:"services"`
}

// Load reads the config. It returns a nil project when nothing can be loaded;
// the diagnostics then say why.
func Load(opts Options) (*Project, []diag.Diagnostic) {
	path := opts.ConfigPath
	if path == "" {
		path = DefaultConfig
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, []diag.Diagnostic{located(diag.New(diag.ConfigNotFound, "cannot resolve config path %q: %v", path, err), path)}
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		d := diag.New(diag.ConfigNotFound, "asyncapi-gen config not readable: %v", unwrapPathError(err))
		if errors.Is(err, fs.ErrNotExist) {
			d = diag.New(diag.ConfigNotFound, "asyncapi-gen config not found")
			d.Hint = `run in the directory that holds asyncapi-gen.yaml, or pass -c <path>`
		}
		return nil, []diag.Diagnostic{located(d, path)}
	}
	file := filepath.ToSlash(filepath.Base(abs))
	at := func(d diag.Diagnostic, line int) diag.Diagnostic {
		d.File, d.Line = file, line
		return d
	}

	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return nil, []diag.Diagnostic{at(diag.New(diag.ConfigInvalid, "cannot parse config: %s", strings.TrimPrefix(err.Error(), "yaml: ")), 0)}
	}
	var cfg config
	if err := root.Decode(&cfg); err != nil {
		return nil, []diag.Diagnostic{at(diag.New(diag.ConfigInvalid, "wrong type in config: %s", typeErrorText(err)), 0)}
	}

	var ds []diag.Diagnostic
	switch {
	case cfg.Version == nil:
		ds = append(ds, at(diag.New(diag.ConfigVersion, "config version is missing; want version: %d", SupportedVersion), keyLine(&root, "version")))
	case *cfg.Version != SupportedVersion:
		ds = append(ds, at(diag.New(diag.ConfigVersion, "config version %d is not supported; want %d", *cfg.Version, SupportedVersion), keyLine(&root, "version")))
	}
	format := cfg.Output.Format
	switch format {
	case "":
		format = "yaml"
	case "yaml", "json":
	default:
		ds = append(ds, at(diag.New(diag.ConfigInvalid, `output.format must be "yaml" or "json", got %q`, format), keyLine(&root, "output")))
	}
	if len(cfg.Services) == 0 {
		ds = append(ds, at(diag.New(diag.ConfigInvalid, "config lists no services"), keyLine(&root, "services")))
	}
	for i, s := range cfg.Services {
		if s.Name == "" {
			ds = append(ds, at(diag.New(diag.ConfigInvalid, "services[%d] has no name", i), keyLine(&root, "services")))
		}
	}
	if diag.HasErrors(ds) {
		return nil, ds
	}

	dir := filepath.Dir(abs)
	outDir := cfg.Output.Dir
	if outDir == "" {
		outDir = "docs/asyncapi"
	}
	outDir = resolve(dir, outDir)
	if opts.OutDir != "" {
		if o, err := filepath.Abs(opts.OutDir); err == nil {
			outDir = o
		}
	}

	p := &Project{ConfigPath: abs, Dir: dir}
	known := make([]string, 0, len(cfg.Services))
	for _, s := range cfg.Services {
		known = append(known, s.Name)
		if len(opts.Services) > 0 && !slices.Contains(opts.Services, s.Name) {
			continue
		}
		docPath := filepath.Join(outDir, s.Name+"."+format)
		if s.Output != "" {
			docPath = resolve(dir, s.Output)
		}
		p.Services = append(p.Services, Service{Name: s.Name, DocPath: docPath})
	}
	for _, name := range opts.Services {
		if !slices.Contains(known, name) {
			d := diag.New(diag.UnknownService, "unknown service %q", name)
			d.Hint = "configured services: " + strings.Join(known, ", ")
			ds = append(ds, d)
		}
	}
	if len(p.Services) == 0 {
		return nil, ds
	}
	return p, ds
}

func resolve(dir, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(dir, filepath.FromSlash(path))
}

func located(d diag.Diagnostic, path string) diag.Diagnostic {
	d.File = filepath.ToSlash(path)
	return d
}

func unwrapPathError(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	return err
}

func typeErrorText(err error) string {
	var te *yaml.TypeError
	if errors.As(err, &te) {
		return strings.Join(te.Errors, "; ")
	}
	return err.Error()
}

// keyLine returns the line of a top-level key, or 0.
func keyLine(root *yaml.Node, key string) int {
	if root.Kind != yaml.DocumentNode || len(root.Content) == 0 {
		return 0
	}
	m := root.Content[0]
	if m.Kind != yaml.MappingNode {
		return 0
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i].Line
		}
	}
	return 0
}

// String describes the project for logs.
func (p *Project) String() string {
	return fmt.Sprintf("%s (%d services)", p.ConfigPath, len(p.Services))
}
