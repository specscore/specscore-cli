package projectdef

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// FormalProviderLean4 names the Lean 4 formal provider, the only one the first
// release supports (repo-config#req:formal-block-shape).
const FormalProviderLean4 = "lean4"

// formalToolchainFiles maps each supported provider to the file that pins its
// toolchain; a formal project MUST contain it.
var formalToolchainFiles = map[string]string{
	FormalProviderLean4: "lean-toolchain",
}

// FormalConfigError is the hard error a malformed `formal:` block raises
// (repo-config#req:formal-block-shape). It names the offending entry. Callers
// that tolerate other config problems can single it out with errors.As, since
// a swallowed formal error would silently switch formal checking off.
type FormalConfigError struct {
	// Entry names the offending entry, such as `formal.lean4.projects[0]`.
	Entry string
	// Problem says what is wrong with it.
	Problem string
}

// Error implements error.
func (e *FormalConfigError) Error() string {
	return fmt.Sprintf("invalid formal block: %s: %s (repo-config#req:formal-block-shape)", e.Entry, e.Problem)
}

func formalErr(entry, format string, args ...any) error {
	return &FormalConfigError{Entry: entry, Problem: fmt.Sprintf(format, args...)}
}

// FormalProviderConfig is one provider's entry in the `formal:` block.
type FormalProviderConfig struct {
	// Projects are repository-root-relative paths, each the root of one
	// formal project.
	Projects []string       `yaml:"projects"`
	Extras   map[string]any `yaml:",inline"`
}

// FormalConfig is the optional `formal:` block that opts a project into formal
// specifications (repo-config#req:formal-block-optional). Each key names a
// provider. A nil *FormalConfig means the project did not opt in, and tools
// MUST NOT run any formal check or require any formal toolchain.
type FormalConfig struct {
	Providers map[string]FormalProviderConfig
}

// ProviderNames returns the configured provider names, sorted.
func (f *FormalConfig) ProviderNames() []string {
	names := make([]string, 0, len(f.Providers))
	for name := range f.Providers {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// MarshalYAML writes the block back as a provider-keyed mapping.
func (f FormalConfig) MarshalYAML() (any, error) {
	return f.Providers, nil
}

// UnmarshalYAML parses and shape-checks the block. Every problem is a hard
// *FormalConfigError: unlike other unknown fields, an unknown provider is never
// preserved, because a misspelt provider would switch formal checking off
// without notice. Checks that need the file system run in ValidateOnDisk.
func (f *FormalConfig) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.MappingNode {
		return formalErr("formal", "must be a mapping of provider names to {projects: [...]}; supported providers: %s", supportedFormalProviders())
	}
	if len(node.Content) == 0 {
		return emptyFormalErr()
	}
	f.Providers = map[string]FormalProviderConfig{}
	var listed []formalListedPath
	for i := 0; i+1 < len(node.Content); i += 2 {
		name, val := node.Content[i].Value, node.Content[i+1]
		entry := "formal." + name
		if _, ok := formalToolchainFiles[name]; !ok {
			return formalErr(entry, "unknown formal provider; supported providers: %s", supportedFormalProviders())
		}
		var provider FormalProviderConfig
		if val.Kind != yaml.MappingNode {
			return formalErr(entry, "must be a mapping with a `projects` list")
		}
		if err := val.Decode(&provider); err != nil {
			return formalErr(entry, "cannot be read: %v", err)
		}
		if len(provider.Projects) == 0 {
			return formalErr(entry+".projects", "must be a non-empty list of repository-root-relative paths")
		}
		for j, raw := range provider.Projects {
			cleaned, err := cleanFormalProject(fmt.Sprintf("%s.projects[%d]", entry, j), raw)
			if err != nil {
				return err
			}
			listed = append(listed, formalListedPath{entry: fmt.Sprintf("%s.projects[%d]", entry, j), raw: raw, path: cleaned})
		}
		f.Providers[name] = provider
	}
	return checkFormalOverlap(listed)
}

func emptyFormalErr() error {
	return formalErr("formal", "is empty; name at least one provider (supported providers: %s) or remove the block", supportedFormalProviders())
}

func supportedFormalProviders() string {
	names := make([]string, 0, len(formalToolchainFiles))
	for name := range formalToolchainFiles {
		names = append(names, name)
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

// cleanFormalProject rejects an empty, absolute or `..` path and returns the
// slash-separated cleaned form.
func cleanFormalProject(entry, raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", formalErr(entry, "must be a non-empty path")
	}
	slashed := strings.ReplaceAll(raw, `\`, "/")
	if strings.HasPrefix(slashed, "/") || filepath.IsAbs(raw) || (len(slashed) >= 2 && slashed[1] == ':') {
		return "", formalErr(entry, "%q is an absolute path; use a path relative to the repository root", raw)
	}
	for _, segment := range strings.Split(slashed, "/") {
		if segment == ".." {
			return "", formalErr(entry, "%q contains a `..` segment; use a path inside the repository root", raw)
		}
	}
	return path.Clean(slashed), nil
}

type formalListedPath struct {
	entry string
	raw   string
	path  string
}

// checkFormalOverlap rejects a path that equals, contains or sits inside
// another listed path, under any provider. The first offending pair in
// declaration order is reported, naming the later entry.
func checkFormalOverlap(listed []formalListedPath) error {
	for j := 1; j < len(listed); j++ {
		for i := 0; i < j; i++ {
			if pathsOverlap(listed[i].path, listed[j].path) {
				return formalErr(listed[j].entry, "%q duplicates or nests with %s (%q); formal projects must not equal, contain or sit inside one another", listed[j].raw, listed[i].entry, listed[i].raw)
			}
		}
	}
	return nil
}

func pathsOverlap(a, b string) bool {
	return a == b || a == "." || b == "." || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/")
}

// ValidateOnDisk checks the file-system half of repo-config#req:formal-block-shape
// for a block read from root, the directory holding specscore.yaml: each path
// resolves, after following symlinks, to a directory inside root that holds the
// provider's pinned toolchain file, and no two paths resolve to the same or
// nested directories. It returns a *FormalConfigError naming the first
// offending entry.
func (f *FormalConfig) ValidateOnDisk(root string) error {
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return formalErr("formal", "repository root %q cannot be resolved: %v", root, err)
	}
	var resolved []formalListedPath
	for _, name := range f.ProviderNames() {
		for j, raw := range f.Providers[name].Projects {
			entry := fmt.Sprintf("formal.%s.projects[%d]", name, j)
			real, err := filepath.EvalSymlinks(filepath.Join(realRoot, filepath.FromSlash(raw)))
			if err != nil {
				return formalErr(entry, "%q does not exist or cannot be resolved: %v", raw, err)
			}
			if real != realRoot && !strings.HasPrefix(real, realRoot+string(filepath.Separator)) {
				return formalErr(entry, "%q resolves to %q, outside the repository root", raw, real)
			}
			if info, err := os.Stat(real); err != nil || !info.IsDir() {
				return formalErr(entry, "%q is not a directory", raw)
			}
			toolchain := formalToolchainFiles[name]
			if info, err := os.Stat(filepath.Join(real, toolchain)); err != nil || info.IsDir() {
				return formalErr(entry, "%q has no %s file; each formal project pins its own toolchain", raw, toolchain)
			}
			resolved = append(resolved, formalListedPath{entry: entry, raw: raw, path: filepath.ToSlash(real)})
		}
	}
	return checkFormalOverlap(resolved)
}

// formalBlockIsNull reports whether the top-level `formal:` key is present
// with no value (null). yaml.v3 decodes that, like an absent key, to a nil
// pointer, and treating it as "not opted in" would hide a half-written block.
func formalBlockIsNull(data []byte) bool {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil || doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		return false
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return false
	}
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == "formal" {
			return root.Content[i+1].Tag == "!!null"
		}
	}
	return false
}

// AsFormalConfigError reports whether err is, or wraps, a *FormalConfigError.
func AsFormalConfigError(err error) (*FormalConfigError, bool) {
	var fe *FormalConfigError
	if errors.As(err, &fe) {
		return fe, true
	}
	return nil, false
}
