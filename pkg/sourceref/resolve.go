package sourceref

import (
	"cmp"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/specscore/specscore-cli/pkg/feature"
	"github.com/specscore/specscore-cli/pkg/gitremote"
	"github.com/specscore/specscore-cli/pkg/projectdef"
)

// LocalResolver resolves source references only from the current project and
// explicitly configured local projects. It never fetches from a network.
type LocalResolver struct {
	specRoot     string
	repoRoot     string
	selfIdentity string
	// checkoutRoot and projectPrefix place this project in its git checkout
	// (RepositoryLocation): a same-repository URL is relative to checkoutRoot.
	checkoutRoot  string
	projectPrefix string
	repos         map[string][]string
	projectPaths  []string
}

// NewLocalResolver builds an offline resolver for a project's spec directory.
// The project's identity is ProjectIdentity's: what its specscore.yaml
// declares, completed from its git origin
// (source-references#req:git-remote-default).
func NewLocalResolver(specRoot string) *LocalResolver {
	specRoot = filepath.Clean(specRoot)
	repoRoot := repoRootForSpecRoot(specRoot)
	// A project with no specscore.yaml was found by its spec/features/ tree,
	// so it is the directory that holds the spec root.
	projectDir := repoRoot
	if repoRoot == specRoot && !hasSpecConfig(specRoot) {
		projectDir = filepath.Dir(specRoot)
	}
	checkoutRoot, prefix := RepositoryLocation(projectDir)
	r := &LocalResolver{specRoot: specRoot, repoRoot: repoRoot, checkoutRoot: checkoutRoot, projectPrefix: prefix, repos: map[string][]string{}}
	// The identity is read from the project's directory, which exists even
	// when its spec root does not (a monorepo whose root holds no spec/).
	r.selfIdentity, _ = ProjectIdentity(projectDir)
	cfg, err := projectdef.ReadSpecConfig(repoRoot)
	if err != nil {
		return r
	}
	for _, entry := range cfg.Projects {
		dir := entry
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(repoRoot, entry)
		}
		dir = filepath.Clean(dir)
		r.projectPaths = append(r.projectPaths, dir)
		if identity, ok := configuredProjectIdentity(dir); ok {
			r.repos[identity] = append(r.repos[identity], dir)
		}
	}
	return r
}

// ValidateRequirementCitation proves a feature #REQ:<id> citation resolves to
// one real Markdown H4 outside fenced code. A feature without a fragment is a
// resource citation and is checked for existence only. Other non-empty
// fragments are rejected rather than being silently treated as live.
func (r *LocalResolver) ValidateRequirementCitation(ref *Reference) ([]byte, error) {
	if ref != nil && ref.Fragment != "" && !strings.HasPrefix(ref.Fragment, "REQ:") {
		return nil, fmt.Errorf("unsupported fragment %q; only #REQ:<id> is an addressable requirement anchor", ref.Fragment)
	}
	return r.validateFeatureCitation(ref, requirementAnchorExists)
}

// ValidateFeatureCitation proves a Feature, REQ, or AC citation resolves from
// the current project or an explicitly configured local mirror. Typed source
// directives use lowercase #req: and #ac: fragments; legacy uppercase #REQ:
// and #AC: spellings remain accepted.
// specscore:implements https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/code/deps#req:offline-typed-source-link-check
func (r *LocalResolver) ValidateFeatureCitation(ref *Reference) ([]byte, error) {
	return r.validateFeatureCitation(ref, featureAnchorExists)
}

// TargetKey identifies what a Feature citation names, independent of how it is
// spelled: the absolute Feature directory it resolves to plus the normalised
// fragment and any revision pin. A short link and a same-repository URL to one heading share a key;
// the same short link in two nested projects does not. A citation that does not
// resolve to a place is keyed by its canonical form.
func (r *LocalResolver) TargetKey(ref *Reference) string {
	fallback := ref.CanonicalTyped()
	root, _, cross, err := r.targetRoots(ref)
	if err != nil {
		return fallback
	}
	path := ref.ResolvedPath
	if !cross {
		if root, path, _, err = r.sameRepoTarget(ref); err != nil {
			return fallback
		}
	}
	// Abs fails only when the working directory is gone; the key then stays
	// relative, which still tells two targets apart.
	dir, _ := filepath.Abs(filepath.Join(root, filepath.FromSlash(path)))
	// A revision pin reads other bytes than the working tree. It precedes the
	// fragment, so no fragment can spell one: a key has its first `#` before
	// any `?ref=` only when it is unpinned.
	pin := ""
	if ref.Ref != "" {
		pin = "?ref=" + ref.Ref
	}
	return filepath.ToSlash(dir) + pin + "#" + normalizeTypedFragment(ref.Fragment)
}

func (r *LocalResolver) validateFeatureCitation(ref *Reference, validateAnchor func(string, string) error) ([]byte, error) {
	if ref == nil || ref.Type != "feature" {
		return nil, fmt.Errorf("target is not a Feature")
	}
	root, repoRoot, cross, err := r.targetRoots(ref)
	if err != nil {
		return nil, err
	}
	path, gitPath := ref.ResolvedPath, ref.ResolvedPath
	if !cross {
		if root, path, gitPath, err = r.sameRepoTarget(ref); err != nil {
			return nil, err
		}
	}
	readme := filepath.Join(root, filepath.FromSlash(path), "README.md")
	if escapes(root, readme) {
		return nil, fmt.Errorf("target path escapes the resolved repository")
	}
	var data []byte
	if ref.Ref != "" {
		revision, err := verifyCheckedOutRef(repoRoot, ref.Ref)
		if err != nil {
			return nil, err
		}
		data, err = gitShowFile(repoRoot, revision, gitPath+"/README.md")
		if err != nil {
			return nil, fmt.Errorf("target Feature does not resolve: %w", err)
		}
	} else {
		if cross {
			if cleanErr := verifyTrackedClean(repoRoot, filepath.ToSlash(filepath.Join(ref.ResolvedPath, "README.md"))); cleanErr != nil {
				return nil, cleanErr
			}
		}
		if cross {
			data, err = gitShowFile(repoRoot, "HEAD", filepath.ToSlash(filepath.Join(ref.ResolvedPath, "README.md")))
		} else {
			data, err = os.ReadFile(readme)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("target Feature does not resolve: %w", err)
	}
	if err := validateAnchor(string(data), ref.Fragment); err != nil {
		return nil, err
	}
	return data, nil
}

// sameRepoTarget locates a Feature of this repository: the spec root that
// holds it, its path below that root, and its path in the git tree. A short
// form is relative to this project. A URL is relative to the repository: a
// Feature under this project's directory resolves here, and any other resolves
// in the project nested at its directory, which must have a specscore.yaml.
// specscore:implements https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/code/deps#req:nested-project-resolution
func (r *LocalResolver) sameRepoTarget(ref *Reference) (root, path, gitPath string, err error) {
	own := func(inside string) (string, string, string, error) {
		return r.specRoot, strings.TrimPrefix(inside, "spec/"), joinSlash(r.projectPrefix, inside), nil
	}
	if ref.CrossRepoSuffix == "" {
		return own(ref.ResolvedPath)
	}
	if inside, ok := strings.CutPrefix(ref.ResolvedPath, r.projectPrefix+"/"); ok && strings.HasPrefix(inside, featuresDir) {
		return own(inside)
	}
	project, rest := ref.ProjectPath()
	if project == r.projectPrefix {
		return own(rest)
	}
	dir := filepath.Join(r.checkoutRoot, filepath.FromSlash(project))
	if escapes(r.checkoutRoot, dir) {
		return "", "", "", fmt.Errorf("target path escapes the resolved repository")
	}
	if project != "" {
		if _, statErr := os.Stat(filepath.Join(dir, projectdef.SpecConfigFile)); statErr != nil {
			return "", "", "", fmt.Errorf("%s holds no SpecsCore project (no %s), so %s is not a Feature of this repository", project, projectdef.SpecConfigFile, ref.ResolvedPath)
		}
	}
	return filepath.Join(dir, "spec"), strings.TrimPrefix(rest, "spec/"), ref.ResolvedPath, nil
}

func joinSlash(dir, path string) string {
	if dir == "" {
		return path
	}
	return dir + "/" + path
}

// escapes reports whether path lies outside root.
func escapes(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// RepositoryLocation places the project at projectRoot in its git checkout:
// the checkout's root and the project's directory inside it, "" for the
// checkout's root project. Same-repository URLs are relative to that root, so
// a project nested at examples/w owns examples/w/spec/features/. A project
// whose identity (ProjectIdentity) is not its checkout's origin is a
// repository of its own (a vendored copy, a fixture), and so is a project
// outside git: each is its own root.
// specscore:implements https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/code/deps#req:nested-project-resolution
func RepositoryLocation(projectRoot string) (checkoutRoot, prefix string) {
	out, err := exec.Command("git", "-C", projectRoot, "rev-parse", "--show-toplevel", "--show-prefix").Output()
	if err != nil {
		return projectRoot, ""
	}
	lines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
	if len(lines) != 2 || strings.TrimSuffix(lines[1], "/") == "" {
		return projectRoot, ""
	}
	if identity, origin := projectIdentity(projectRoot); identity != origin {
		return projectRoot, ""
	}
	return lines[0], strings.TrimSuffix(lines[1], "/")
}

// ProjectIdentity is the host/org/repo a project goes by: each of
// project.host, project.org and project.repo its specscore.yaml declares, and
// its git origin's value for each one it leaves out. ok is false when a field
// is still empty. `spec lint` completes an identity the same way.
func ProjectIdentity(projectRoot string) (string, bool) {
	identity, _ := projectIdentity(projectRoot)
	return identity, identity != ""
}

// projectIdentity returns ProjectIdentity's value, "" when incomplete, and
// the git origin's identity, "" when the origin is unknown.
func projectIdentity(projectRoot string) (identity, origin string) {
	var host, org, repo string
	if cfg, err := projectdef.ReadSpecConfig(projectRoot); err == nil && cfg.Project != nil {
		host, org, repo = cfg.Project.Host, cfg.Project.Org, cfg.Project.Repo
	}
	if url, err := gitremote.OriginURL(projectRoot); err == nil {
		if remote, ok := gitremote.Parse(url); ok {
			origin = remote.Host + "/" + remote.Owner + "/" + remote.Repo
			host, org, repo = cmp.Or(host, remote.Host), cmp.Or(org, remote.Owner), cmp.Or(repo, remote.Repo)
		}
	}
	if host == "" || org == "" || repo == "" {
		return "", origin
	}
	return host + "/" + org + "/" + repo, origin
}

func (r *LocalResolver) targetRoots(ref *Reference) (root, repoRoot string, cross bool, err error) {
	root, repoRoot = r.specRoot, r.repoRoot
	if ref.CrossRepoSuffix == "" {
		return root, repoRoot, false, nil
	}
	identity := strings.TrimPrefix(ref.CrossRepoSuffix, "@")
	if identity == r.selfIdentity {
		return root, repoRoot, false, nil
	}
	matches := r.repos[identity]
	switch len(matches) {
	case 0:
		return "", "", true, fmt.Errorf("repository %q is unavailable; add an identity-matching local path to specscore.yaml projects: (offline resolution never fetches)", identity)
	case 1:
		return matches[0], matches[0], true, nil
	default:
		return "", "", true, fmt.Errorf("repository %q is ambiguous across configured local paths: %s", identity, strings.Join(matches, ", "))
	}
}

func repoRootForSpecRoot(specRoot string) string {
	if _, err := os.Stat(filepath.Join(specRoot, projectdef.SpecConfigFile)); err == nil {
		return specRoot
	}
	parent := filepath.Dir(specRoot)
	if _, err := os.Stat(filepath.Join(parent, projectdef.SpecConfigFile)); err == nil {
		return parent
	}
	return specRoot
}

func hasSpecConfig(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, projectdef.SpecConfigFile))
	return err == nil
}

// configuredProjectIdentity is the complete identity a configured local
// project declares: a mirror is matched by what it says it is.
func configuredProjectIdentity(dir string) (string, bool) {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return "", false
	}
	cfg, err := projectdef.ReadSpecConfig(dir)
	if err != nil {
		return "", false
	}
	return cfg.ProjectIdentity()
}

var requirementAnchorID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

func requirementAnchorExists(content, fragment string) error {
	if fragment == "" {
		return nil
	}
	if !strings.HasPrefix(fragment, "REQ:") {
		return fmt.Errorf("unsupported fragment %q; only #REQ:<id> is an addressable requirement anchor", fragment)
	}
	id := strings.TrimPrefix(fragment, "REQ:")
	if !requirementAnchorID.MatchString(id) {
		return fmt.Errorf("malformed #REQ anchor %q", fragment)
	}
	return exactAnchorHeadingExists(content, "#### REQ: "+id, id, "requirement", exactLine("#### REQ: "+id))
}

func featureAnchorExists(content, fragment string) error {
	if fragment == "" {
		return nil
	}
	colon := strings.IndexByte(fragment, ':')
	if colon < 0 {
		return fmt.Errorf("unsupported fragment %q; only #REQ:<id> and #AC:<id> are addressable Feature anchors", fragment)
	}
	declares, _, ok := FeatureAnchorHeading(fragment)
	if !ok {
		return fmt.Errorf("unsupported fragment %q; only #REQ:<id> and #AC:<id> are addressable Feature anchors", fragment)
	}
	id := fragment[colon+1:]
	if strings.EqualFold(fragment[:colon], "req") {
		return exactAnchorHeadingExists(content, "#### REQ: "+id, id, "requirement", declares)
	}
	return exactAnchorHeadingExists(content, "### AC: "+id, id, "acceptance criterion", declares)
}

// exactLine matches a line that is exactly want (a REQ heading has one form).
func exactLine(want string) func(string) bool {
	return func(line string) bool { return line == want }
}

// FeatureAnchorHeading returns, for a Feature fragment (`req:<id>` or
// `ac:<id>`, kind in any case), the predicate matching its heading line and
// that heading's Markdown level: an exact `#### REQ: <id>` line (level 4),
// or an Acceptance Criteria heading for id (level 3). ok is false for any
// other fragment. Anchor validation and every reader of an anchor's section
// share it, so they agree on which line is the anchor.
func FeatureAnchorHeading(fragment string) (declares func(string) bool, level int, ok bool) {
	kind, id, _ := strings.Cut(fragment, ":")
	switch strings.ToLower(kind) {
	case "req":
		return exactLine("#### REQ: " + id), 4, true
	case "ac":
		return acHeadingDeclares(id), 3, true
	default:
		return nil, 0, false
	}
}

// acHeadingDeclares matches a line that is an Acceptance Criteria heading for
// id in any form `spec lint` accepts — `### AC: <id>` or the grandfathered
// `### AC: <id> (verifies ...)` — using lint's own definition
// (feature.ACHeadingID) rather than a second copy of it.
func acHeadingDeclares(id string) func(string) bool {
	return func(line string) bool {
		got, ok := feature.ACHeadingID(line)
		return ok && got == id
	}
}

func exactAnchorHeadingExists(content, want, id, kind string, declares func(string) bool) error {
	if !requirementAnchorID.MatchString(id) {
		return fmt.Errorf("malformed %s anchor %q", kind, want)
	}
	count := 0
	ScanMarkdownLines(content, func(line string, live bool) bool {
		if live && declares(line) {
			count++
		}
		return true
	})
	switch count {
	case 0:
		return fmt.Errorf("missing exact heading %q", want)
	case 1:
		return nil
	default:
		return fmt.Errorf("ambiguous %s anchor %q: found %d exact headings", kind, want, count)
	}
}

func fenceMarker(line string) (byte, int) {
	if len(line) < 3 || (line[0] != '`' && line[0] != '~') {
		return 0, 0
	}
	marker, length := line[0], 0
	for length < len(line) && line[length] == marker {
		length++
	}
	if length < 3 {
		return 0, 0
	}
	return marker, length
}

func verifyCheckedOutRef(repoRoot, ref string) (string, error) {
	head, err := gitRevision(repoRoot, "HEAD")
	if err != nil {
		return "", fmt.Errorf("cannot verify ?ref=%q against a local checkout: %w", ref, err)
	}
	want, err := gitRevision(repoRoot, ref+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("?ref=%q is not available in the configured local checkout (offline resolution never fetches)", ref)
	}
	if head != want {
		return "", fmt.Errorf("?ref=%q resolves to %s but the configured local checkout is at %s", ref, want, head)
	}
	return want, nil
}
func gitRevision(repoRoot, revision string) (string, error) {
	out, err := exec.Command("git", "-C", repoRoot, "rev-parse", "--verify", "--end-of-options", revision).Output()
	return strings.TrimSpace(string(out)), err
}
func gitShowFile(repoRoot, revision, path string) ([]byte, error) {
	return exec.Command("git", "-C", repoRoot, "show", revision+":"+path).Output()
}

func verifyTrackedClean(repoRoot, path string) error {
	if err := exec.Command("git", "-C", repoRoot, "ls-files", "--error-unmatch", "--", path).Run(); err != nil {
		return fmt.Errorf("cross-repo target %q is not tracked in the configured local checkout", path)
	}
	if err := exec.Command("git", "-C", repoRoot, "diff", "--quiet", "HEAD", "--", path).Run(); err != nil {
		return fmt.Errorf("cross-repo target %q has uncommitted bytes; commit it or cite a verified ?ref=", path)
	}
	return nil
}
