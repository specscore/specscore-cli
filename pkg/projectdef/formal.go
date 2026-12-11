package projectdef

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/specscore/specscore-cli/pkg/gitremote"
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

// UnmarshalYAML parses and shape-checks the block. Every problem is a hard
// *FormalConfigError: unlike other unknown fields, an unknown provider is never
// preserved, because a misspelt provider would switch formal checking off
// without notice. Checks that need the file system run in ValidateOnDisk.
func (f *FormalConfig) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.MappingNode {
		return formalErr("formal", "must be a mapping of provider names to {projects: [...]}; supported providers: %s", supportedFormalProviders())
	}
	pairs := mappingPairs(node)
	if len(pairs) == 0 {
		return emptyFormalErr()
	}
	f.Providers = map[string]FormalProviderConfig{}
	var listed []formalListedPath
	firstLine := map[string]int{}
	for _, pair := range pairs {
		keyNode, val := pair[0], resolveAlias(pair[1])
		name := keyNode.Value
		entry := "formal." + name
		if _, ok := formalToolchainFiles[name]; !ok {
			return formalErr(entry, "unknown formal provider; supported providers: %s", supportedFormalProviders())
		}
		// A second key must not overwrite the first: two declarations could
		// hide an invalid one before it is ever validated.
		if line, dup := firstLine[name]; dup {
			return formalErr(entry, "duplicate provider key (first declared on line %d)", line)
		}
		firstLine[name] = keyNode.Line
		if val.Kind != yaml.MappingNode {
			return formalErr(entry, "must be a mapping with a `projects` list")
		}
		items, err := formalProjectItems(entry, val)
		if err != nil {
			return err
		}
		var provider FormalProviderConfig
		if err := val.Decode(&provider); err != nil {
			return formalErr(entry, "cannot be read: %v", err)
		}
		for j, raw := range items {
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

// formalProjectItems reads a provider's `projects` list from its YAML nodes,
// before any decoding can coerce or drop an entry: it must be a non-empty
// sequence whose every item is a string scalar.
func formalProjectItems(entry string, provider *yaml.Node) ([]string, error) {
	var list *yaml.Node
	for _, pair := range mappingPairs(provider) {
		if pair[0].Value == "projects" {
			list = resolveAlias(pair[1])
		}
	}
	if list == nil || list.Kind != yaml.SequenceNode || len(list.Content) == 0 {
		return nil, formalErr(entry+".projects", "must be a non-empty list of repository-root-relative paths")
	}
	items := make([]string, len(list.Content))
	for j, item := range list.Content {
		item = resolveAlias(item)
		if item.Kind != yaml.ScalarNode || item.Tag != "!!str" {
			return nil, formalErr(fmt.Sprintf("%s.projects[%d]", entry, j), "must be a non-empty string path, not %s", formalNodeKind(item))
		}
		items[j] = item.Value
	}
	return items, nil
}

// resolveAlias follows a YAML alias to the node it names, so an entry is
// validated as what it stands for.
func resolveAlias(n *yaml.Node) *yaml.Node {
	for n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	return n
}

func formalNodeKind(n *yaml.Node) string {
	switch {
	case n.Kind == yaml.ScalarNode && n.Tag == "!!null":
		return "null"
	case n.Kind == yaml.ScalarNode:
		return "a " + strings.TrimPrefix(n.Tag, "!!") + " value"
	case n.Kind == yaml.SequenceNode:
		return "a list"
	default:
		return "a mapping"
	}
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

// RepositoryBoundary is the repository root a project's `formal.projects`
// paths are relative to and bounded by. A project nested in a git checkout
// whose identity is the checkout's origin (what its specscore.yaml declares,
// completed from the origin) is part of that repository: the checkout root, as
// for same-repository links. A project with another identity (a vendored copy,
// a fixture), or outside git, is a repository of its own: its own directory.
func RepositoryBoundary(dir string, cfg SpecConfig) string {
	out, err := exec.Command("git", "-C", dir, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return dir
	}
	var host, org, repo string
	if cfg.Project != nil {
		host, org, repo = cfg.Project.Host, cfg.Project.Org, cfg.Project.Repo
	}
	var origin string
	if url, err := gitremote.OriginURL(dir); err == nil {
		if remote, ok := gitremote.Parse(url); ok {
			origin = remote.Host + "/" + remote.Owner + "/" + remote.Repo
			host, org, repo = cmp.Or(host, remote.Host), cmp.Or(org, remote.Owner), cmp.Or(repo, remote.Repo)
		}
	}
	identity := ""
	if host != "" && org != "" && repo != "" {
		identity = host + "/" + org + "/" + repo
	}
	// No identity is not a shared identity: a checkout with no origin and a
	// project that declares none leaves the project its own repository.
	if identity == "" || identity != origin {
		return dir
	}
	return strings.TrimRight(string(out), "\n")
}

// ValidateOnDisk checks the file-system half of repo-config#req:formal-block-shape
// against boundary (RepositoryBoundary): each path, relative to it, resolves
// after following symlinks to a directory inside it that holds the provider's
// pinned toolchain as a regular file inside it, and no two paths are the same
// directory or nested. It returns a *FormalConfigError naming the first
// offending entry.
func (f *FormalConfig) ValidateOnDisk(boundary string) error {
	realRoot, err := filepath.EvalSymlinks(boundary)
	if err != nil {
		return formalErr("formal", "repository root %q cannot be resolved: %v", boundary, err)
	}
	var resolved []formalResolvedDir
	for _, name := range f.ProviderNames() {
		for j, raw := range f.Providers[name].Projects {
			entry := fmt.Sprintf("formal.%s.projects[%d]", name, j)
			// The shape check treats `\` as a separator, so lookup does too.
			slashed := strings.ReplaceAll(raw, `\`, "/")
			real, err := filepath.EvalSymlinks(filepath.Join(realRoot, filepath.FromSlash(slashed)))
			if err != nil {
				return formalErr(entry, "%q does not exist or cannot be resolved: %v", raw, err)
			}
			if !within(realRoot, real) {
				return formalErr(entry, "%q resolves to %q, outside the repository root", raw, real)
			}
			if info, err := os.Stat(real); err != nil || !info.IsDir() {
				return formalErr(entry, "%q is not a directory", raw)
			}
			toolchain := formalToolchainFiles[name]
			pinned, err := filepath.EvalSymlinks(filepath.Join(real, toolchain))
			if err != nil || !within(realRoot, pinned) {
				return formalErr(entry, "%q has no %s file inside the repository; each formal project pins its own toolchain", raw, toolchain)
			}
			if info, err := os.Stat(pinned); err != nil || !info.Mode().IsRegular() {
				return formalErr(entry, "%q has no %s file inside the repository; each formal project pins its own toolchain", raw, toolchain)
			}
			resolved = append(resolved, formalResolvedDir{entry: entry, raw: raw, dir: real})
		}
	}
	return checkResolvedOverlap(resolved)
}

// within reports whether path is root or lies below it.
func within(root, path string) bool {
	return path == root || strings.HasPrefix(path, root+string(filepath.Separator))
}

type formalResolvedDir struct {
	entry, raw, dir string
}

// checkResolvedOverlap rejects two entries that are the same directory or one
// inside the other, by directory identity (os.SameFile) rather than by
// spelling, so case variants on a case-insensitive volume and symlink aliases
// are caught.
func checkResolvedOverlap(dirs []formalResolvedDir) error {
	for j := 1; j < len(dirs); j++ {
		for i := 0; i < j; i++ {
			if sameOrNested(dirs[i].dir, dirs[j].dir) {
				return formalErr(dirs[j].entry, "%q duplicates or nests with %s (%q); formal projects must not equal, contain or sit inside one another", dirs[j].raw, dirs[i].entry, dirs[i].raw)
			}
		}
	}
	return nil
}

// sameOrNested reports whether a and b are the same directory, or either is an
// ancestor of the other. Both exist: they were just resolved.
func sameOrNested(a, b string) bool {
	return isSameOrAncestor(a, b) || isSameOrAncestor(b, a)
}

func isSameOrAncestor(ancestor, dir string) bool {
	want, _ := os.Stat(ancestor)
	for p := dir; ; p = filepath.Dir(p) {
		if info, err := os.Stat(p); err == nil && os.SameFile(want, info) {
			return true
		}
		if parent := filepath.Dir(p); parent == p {
			return false
		}
	}
}

// formalBlockIsNull reports whether `formal` is present with no value (null).
// yaml.v3 decodes that, like an absent key, to a nil pointer, and treating it as
// "not opted in" would hide a half-written block. Presence is decided on the
// merged mapping, so a null reached through an alias or a `<<` merge counts.
func formalBlockIsNull(value *yaml.Node) bool {
	return value.Kind == yaml.ScalarNode && value.Tag == "!!null"
}

// mappingPairs returns the key/value pairs of a mapping node the way YAML
// reads it: explicit pairs first, then pairs from `<<` merge sources (a
// mapping, an alias to one, or a sequence of them, in order) for keys not
// already present. Every level of the `formal` block reads through it, so a
// merge or alias works at any depth, and no other key in the file matters.
func mappingPairs(n *yaml.Node) [][2]*yaml.Node {
	n = resolveAlias(n)
	if n.Kind != yaml.MappingNode {
		return nil
	}
	var pairs [][2]*yaml.Node
	var merges []*yaml.Node
	seen := map[string]bool{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		key, value := n.Content[i], n.Content[i+1]
		if key.Kind == yaml.ScalarNode && key.Tag == "!!merge" {
			merges = append(merges, value)
			continue
		}
		pairs = append(pairs, [2]*yaml.Node{key, value})
		seen[key.Value] = true
	}
	for _, m := range merges {
		sources := []*yaml.Node{m}
		if m = resolveAlias(m); m.Kind == yaml.SequenceNode {
			sources = m.Content
		}
		for _, source := range sources {
			var added []string
			for _, pair := range mappingPairs(source) {
				if !seen[pair[0].Value] {
					pairs = append(pairs, pair)
					added = append(added, pair[0].Value)
				}
			}
			for _, key := range added {
				seen[key] = true
			}
		}
	}
	return pairs
}

// dropFormalKey removes every `formal` key from a mapping node and from the
// mappings it merges in, so a decode of what is left never reads the block.
func dropFormalKey(n *yaml.Node) {
	n = resolveAlias(n)
	if n.Kind != yaml.MappingNode {
		return
	}
	kept := n.Content[:0]
	for i := 0; i+1 < len(n.Content); i += 2 {
		key, value := n.Content[i], n.Content[i+1]
		switch {
		case key.Kind == yaml.ScalarNode && key.Tag == "!!merge":
			if m := resolveAlias(value); m.Kind == yaml.SequenceNode {
				for _, source := range m.Content {
					dropFormalKey(source)
				}
			} else {
				dropFormalKey(m)
			}
		case key.Kind == yaml.ScalarNode && key.Value == "formal":
			continue
		}
		kept = append(kept, key, value)
	}
	n.Content = kept
}

// lookupFormalKey finds the `formal` value of the top-level mapping. A second
// `formal` key is a hard error naming it: one declaration could hide the other.
func lookupFormalKey(n *yaml.Node) (*yaml.Node, bool, error) {
	var found *yaml.Node
	var first int
	for _, pair := range mappingPairs(n) {
		if pair[0].Kind != yaml.ScalarNode || pair[0].Value != "formal" {
			continue
		}
		if found != nil {
			return nil, true, formalErr("formal", "duplicate key (first declared on line %d)", first)
		}
		found, first = resolveAlias(pair[1]), pair[0].Line
	}
	return found, found != nil, nil
}

// scalarOf reads the string value of key in a mapping node, "" when it is
// missing or not a scalar. It never decodes, so nothing else in the mapping
// can fail it.
func scalarOf(n *yaml.Node, key string) string {
	for _, pair := range mappingPairs(n) {
		if pair[0].Value == key && pair[0].Kind == yaml.ScalarNode {
			if v := resolveAlias(pair[1]); v.Kind == yaml.ScalarNode {
				return v.Value
			}
		}
	}
	return ""
}

// ReadFormalConfig reads the optional `formal:` block of dir/specscore.yaml. It
// is nil when the project has none. The block is found on the YAML node tree
// before any typed or generic decode, so no other key (an extension, a complex
// key) can stop it being checked, and it is checked only here: configuration
// and identity lookups through ReadSpecConfig ignore it. A present but empty
// block, a malformed one, or one whose projects fail on disk is a
// *FormalConfigError (repo-config#req:formal-block-shape). It never panics: a
// decode the YAML library cannot survive is reported as a block that cannot be
// read.
func ReadFormalConfig(dir string) (cfg *FormalConfig, err error) {
	defer func() {
		if r := recover(); r != nil {
			cfg, err = nil, formalErr("formal", "cannot be read: %v", r)
		}
	}()
	data, err := os.ReadFile(filepath.Join(dir, SpecConfigFile))
	if err != nil {
		return nil, fmt.Errorf("reading spec config: %w", err)
	}
	if err := ValidateSchemaHeader(data); err != nil {
		return nil, err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parsing spec config: %w", err)
	}
	if len(doc.Content) == 0 {
		return nil, nil
	}
	root := doc.Content[0]
	value, found, err := lookupFormalKey(root)
	if err != nil || !found {
		return nil, err
	}
	if formalBlockIsNull(value) {
		return nil, emptyFormalErr()
	}
	var block FormalConfig
	if err := value.Decode(&block); err != nil {
		return nil, err
	}
	// Only the project identity is read to place the boundary, straight from
	// the nodes; no other key is decoded.
	var project *ProjectConfig
	for _, pair := range mappingPairs(root) {
		if pair[0].Value == "project" && pair[0].Kind == yaml.ScalarNode {
			project = &ProjectConfig{
				Host: scalarOf(pair[1], "host"),
				Org:  scalarOf(pair[1], "org"),
				Repo: scalarOf(pair[1], "repo"),
			}
			break
		}
	}
	if err := block.ValidateOnDisk(RepositoryBoundary(dir, SpecConfig{Project: project})); err != nil {
		return nil, err
	}
	return &block, nil
}

// AsFormalConfigError reports whether err is, or wraps, a *FormalConfigError.
func AsFormalConfigError(err error) (*FormalConfigError, bool) {
	var fe *FormalConfigError
	if errors.As(err, &fe) {
		return fe, true
	}
	return nil, false
}
