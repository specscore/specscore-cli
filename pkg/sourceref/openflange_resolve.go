package sourceref

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/specscore/specscore-cli/pkg/projectdef"
)

// Resolution status constants for OpenFlange and MeaningGraph references.
const (
	OpenFlangeStatusResolved                     = "resolved"
	OpenFlangeStatusInconclusiveOffline          = "inconclusive_offline"
	OpenFlangeStatusInconclusiveCommitNotFetched = "inconclusive_commit_not_fetched"
)

// OpenFlangeResolveOptions configures local/offline resolution for OpenFlange
// and MeaningGraph targets.
type OpenFlangeResolveOptions struct {
	Offline      bool
	ProjectsRoot string
}

// ResolvedOpenFlangeTarget is the outcome of resolving an OpenFlangeTarget.
type ResolvedOpenFlangeTarget struct {
	Target           *OpenFlangeTarget `json:"target"`
	Pin              string            `json:"pin,omitempty"`
	RepoDir          string            `json:"repo_dir,omitempty"`
	FilePath         string            `json:"file_path,omitempty"`
	Status           string            `json:"status"`
	CommitNotFetched bool              `json:"commit_not_fetched,omitempty"`
	Deprecated       bool              `json:"deprecated,omitempty"`
	Reason           string            `json:"reason,omitempty"`
}

type repoDocBytes struct {
	relPath string
	data    []byte
}

type repoFetchOutcome struct {
	repoDir          string
	pinRef           string
	status           string
	commitNotFetched bool
	reason           string
	files            []repoDocBytes
}

func (r *LocalResolver) resolveRepoDocBytes(
	isLocal bool,
	blockName, repoIdentity, host, org, repo, inlineRef string,
	pins []projectdef.RepoPin,
	opts OpenFlangeResolveOptions,
	localCollect func(repoRoot string) ([]repoDocBytes, error),
	matchFile func(relPath string) bool,
) (*repoFetchOutcome, error) {
	if isLocal {
		files, err := localCollect(r.repoRoot)
		if err != nil {
			return nil, fmt.Errorf("scanning local %s files: %w", blockName, err)
		}
		return &repoFetchOutcome{
			repoDir: r.repoRoot,
			status:  OpenFlangeStatusResolved,
			files:   files,
		}, nil
	}

	pin, err := findMatchingPin(blockName, repoIdentity, inlineRef, pins)
	if err != nil {
		return nil, err
	}
	repoDir, ok := r.resolveExternalRepoDir(host, org, repo, opts.ProjectsRoot)
	if !ok {
		if opts.Offline {
			return &repoFetchOutcome{
				pinRef: pin.Ref,
				status: OpenFlangeStatusInconclusiveOffline,
				reason: fmt.Sprintf("repository %q is not available locally (offline mode)", repoIdentity),
			}, nil
		}
		return nil, fmt.Errorf("repository %q is unavailable locally (offline resolution never fetches)", repoIdentity)
	}
	if !gitCommitExists(repoDir, pin.Ref) {
		return &repoFetchOutcome{
			repoDir:          repoDir,
			pinRef:           pin.Ref,
			status:           OpenFlangeStatusInconclusiveCommitNotFetched,
			commitNotFetched: true,
			reason:           fmt.Sprintf("pinned commit %s for %s is not fetched in %s", pin.Ref, repoIdentity, repoDir),
		}, nil
	}
	files, err := gitListTreeFilesFn(repoDir, pin.Ref, matchFile)
	if err != nil {
		return nil, err
	}
	return &repoFetchOutcome{
		repoDir: repoDir,
		pinRef:  pin.Ref,
		status:  OpenFlangeStatusResolved,
		files:   files,
	}, nil
}

// ResolveOpenFlangeTarget resolves an OpenFlangeTarget against same-repo
// documents or a pinned local checkout without implicit network access.
func (r *LocalResolver) ResolveOpenFlangeTarget(t *OpenFlangeTarget, pins []projectdef.RepoPin, opts OpenFlangeResolveOptions) (*ResolvedOpenFlangeTarget, error) {
	if err := ValidateOpenFlangeTarget(t); err != nil {
		return nil, err
	}

	fetched, err := r.resolveRepoDocBytes(
		t.IsLocal(),
		"openflange", t.RepoIdentity(), t.Host, t.Org, t.Repo, t.Ref,
		pins, opts, collectLocalOpenFlangeFiles, isOpenFlangeFile,
	)
	if err != nil {
		return nil, err
	}
	if fetched.status != OpenFlangeStatusResolved {
		return &ResolvedOpenFlangeTarget{
			Target:           t,
			Pin:              fetched.pinRef,
			RepoDir:          fetched.repoDir,
			Status:           fetched.status,
			CommitNotFetched: fetched.commitNotFetched,
			Reason:           fetched.reason,
		}, nil
	}

	var matched []*parsedOpenFlangeDoc
	for _, f := range fetched.files {
		doc, parseErr := parseOpenFlangeDoc(f.relPath, f.data)
		if parseErr != nil {
			return nil, fmt.Errorf("parsing %s: %w", f.relPath, parseErr)
		}
		if doc != nil && doc.ID == t.ID {
			matched = append(matched, doc)
		}
	}

	if len(matched) == 0 {
		return nil, fmt.Errorf("openflange target %q not found", t.ID)
	}
	if len(matched) > 1 {
		return nil, fmt.Errorf("ambiguous openflange target %q: matched %d documents", t.ID, len(matched))
	}

	doc := matched[0]
	if err := validateOpenFlangeFragmentInDoc(doc, t.FragmentKind, t.FragmentID); err != nil {
		return nil, err
	}

	return &ResolvedOpenFlangeTarget{
		Target:     t,
		Pin:        fetched.pinRef,
		RepoDir:    fetched.repoDir,
		FilePath:   doc.RelPath,
		Status:     OpenFlangeStatusResolved,
		Deprecated: strings.EqualFold(doc.Maturity, "deprecated"),
	}, nil
}

func findMatchingPin(blockName, repoIdentity, inlineRef string, pins []projectdef.RepoPin) (projectdef.RepoPin, error) {
	if err := projectdef.ValidateRepoPins(blockName, pins); err != nil {
		return projectdef.RepoPin{}, err
	}
	for _, p := range pins {
		if p.Repo == repoIdentity {
			if inlineRef != "" && inlineRef != p.Ref {
				return projectdef.RepoPin{}, fmt.Errorf("inline ?ref=%s disagrees with configured %s pin %s for %s", inlineRef, blockName, p.Ref, repoIdentity)
			}
			return p, nil
		}
	}
	return projectdef.RepoPin{}, fmt.Errorf("cross-repo reference to %s has no configured pin under %s.pins in specscore.yaml", repoIdentity, blockName)
}

func (r *LocalResolver) resolveExternalRepoDir(host, org, repo, projectsRoot string) (string, bool) {
	identity := host + "/" + org + "/" + repo
	if identity == r.selfIdentity {
		return r.repoRoot, true
	}
	if matches := r.repos[identity]; len(matches) == 1 {
		return matches[0], true
	}
	for _, p := range r.projectPaths {
		slash := filepath.ToSlash(filepath.Clean(p))
		if (strings.HasSuffix(slash, "/"+identity) || strings.HasSuffix(slash, "/"+org+"/"+repo)) && dirExists(p) {
			return p, true
		}
		if dir, ok := checkRepoUnderRoot(p, host, org, repo, false); ok {
			return dir, true
		}
	}
	if projectsRoot != "" {
		if dir, ok := checkRepoUnderRoot(projectsRoot, host, org, repo, false); ok {
			return dir, true
		}
	}
	// Check sibling checkouts (only when .git exists so unrelated dirs are ignored).
	cur := r.repoRoot
	for i := 0; i < 3; i++ {
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		if dir, ok := checkRepoUnderRoot(parent, host, org, repo, true); ok {
			return dir, true
		}
		cur = parent
	}
	return "", false
}

func checkRepoUnderRoot(root, host, org, repo string, requireGit bool) (string, bool) {
	candidates := []string{
		filepath.Join(root, host, org, repo),
		filepath.Join(root, org, repo),
	}
	for _, cand := range candidates {
		if !dirExists(cand) {
			continue
		}
		if requireGit && !pathExists(filepath.Join(cand, ".git")) {
			continue
		}
		return cand, true
	}
	return "", false
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

var gitListTreeFilesFn = gitListTreeFiles
var gitShowFileFn = gitShowFile

func gitCommitExists(repoDir, ref string) bool {
	return exec.Command("git", "-C", repoDir, "cat-file", "-e", ref+"^{commit}").Run() == nil
}

func gitListTreeFiles(repoDir, ref string, match func(relPath string) bool) ([]repoDocBytes, error) {
	out, err := exec.Command("git", "-C", repoDir, "ls-tree", "-r", "--name-only", ref).Output()
	if err != nil {
		return nil, fmt.Errorf("listing files at %s in %s: %w", ref, repoDir, err)
	}
	var docs []repoDocBytes
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		rel := strings.TrimSpace(line)
		if rel == "" || !match(rel) {
			continue
		}
		data, err := gitShowFileFn(repoDir, ref, rel)
		if err != nil {
			return nil, fmt.Errorf("reading %s@%s: %w", rel, ref, err)
		}
		docs = append(docs, repoDocBytes{relPath: rel, data: data})
	}
	return docs, nil
}

func isOpenFlangeFile(rel string) bool {
	base := filepath.Base(filepath.FromSlash(rel))
	return strings.HasSuffix(base, ".flow.yaml") || base == "pipeline.yaml" || base == "OPENFLANGE.md"
}

func collectLocalOpenFlangeFiles(repoRoot string) ([]repoDocBytes, error) {
	var docs []repoDocBytes
	err := filepath.Walk(repoRoot, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if info.IsDir() {
			name := info.Name()
			if name == ".git" || name == ".worktrees" || name == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(repoRoot, path)
		rel = filepath.ToSlash(rel)
		if !isOpenFlangeFile(rel) {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		docs = append(docs, repoDocBytes{relPath: rel, data: data})
		return nil
	})
	return docs, err
}

type parsedOpenFlangeDoc struct {
	RelPath      string
	ID           string
	Maturity     string
	Systems      map[string]parsedOpenFlangeSystem
	Inputs       map[string]parsedOpenFlangePort
	Outputs      map[string]parsedOpenFlangePort
	Flows        []string
	Guarantees   map[string]int
	Expectations map[string]int
}

type parsedOpenFlangeSystem struct {
	Inputs  map[string]parsedOpenFlangePort
	Outputs map[string]parsedOpenFlangePort
}

type parsedOpenFlangePort struct {
	ID string
}

type rawOpenFlangeYAML struct {
	ID       string                       `yaml:"id"`
	Maturity string                       `yaml:"maturity"`
	Systems  map[string]rawOpenFlangeSys  `yaml:"systems"`
	Nodes    map[string]rawOpenFlangeSys  `yaml:"nodes"`
	Inputs   map[string]rawOpenFlangePort `yaml:"inputs"`
	Outputs  map[string]rawOpenFlangePort `yaml:"outputs"`
	Flows    []struct {
		ID string `yaml:"id"`
	} `yaml:"flows"`
}

type rawOpenFlangeSys struct {
	Inputs  map[string]rawOpenFlangePort `yaml:"inputs"`
	Outputs map[string]rawOpenFlangePort `yaml:"outputs"`
}

type rawOpenFlangePort struct {
	ID           string    `yaml:"id"`
	Guarantees   yaml.Node `yaml:"guarantees"`
	Expectations yaml.Node `yaml:"expectations"`
}

func parseOpenFlangeDoc(relPath string, data []byte) (*parsedOpenFlangeDoc, error) {
	yamlBytes := data
	base := filepath.Base(filepath.FromSlash(relPath))
	if base == "OPENFLANGE.md" {
		fm, ok, err := extractMarkdownFrontmatter(data)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, nil
		}
		yamlBytes = fm
	}

	var raw rawOpenFlangeYAML
	if err := yaml.Unmarshal(yamlBytes, &raw); err != nil {
		return nil, err
	}
	if raw.ID == "" && base == "pipeline.yaml" {
		dir := filepath.Base(filepath.Dir(filepath.FromSlash(relPath)))
		if dir != "." && dir != "/" {
			raw.ID = dir
		}
	}
	if raw.ID == "" {
		return nil, nil
	}

	doc := &parsedOpenFlangeDoc{
		RelPath:      relPath,
		ID:           raw.ID,
		Maturity:     raw.Maturity,
		Systems:      make(map[string]parsedOpenFlangeSystem),
		Inputs:       make(map[string]parsedOpenFlangePort),
		Outputs:      make(map[string]parsedOpenFlangePort),
		Guarantees:   make(map[string]int),
		Expectations: make(map[string]int),
	}

	addSystem := func(sysID string, sys rawOpenFlangeSys) {
		ps := parsedOpenFlangeSystem{
			Inputs:  make(map[string]parsedOpenFlangePort, len(sys.Inputs)),
			Outputs: make(map[string]parsedOpenFlangePort, len(sys.Outputs)),
		}
		for k, p := range sys.Inputs {
			ps.Inputs[k] = parsedOpenFlangePort{ID: p.ID}
			collectContractIDs(&p.Expectations, doc.Expectations)
		}
		for k, p := range sys.Outputs {
			ps.Outputs[k] = parsedOpenFlangePort{ID: p.ID}
			collectContractIDs(&p.Guarantees, doc.Guarantees)
		}
		doc.Systems[sysID] = ps
	}
	for id, sys := range raw.Systems {
		addSystem(id, sys)
	}
	for id, node := range raw.Nodes {
		if _, exists := doc.Systems[id]; !exists {
			addSystem(id, node)
		}
	}
	for k, p := range raw.Inputs {
		doc.Inputs[k] = parsedOpenFlangePort{ID: p.ID}
		collectContractIDs(&p.Expectations, doc.Expectations)
	}
	for k, p := range raw.Outputs {
		doc.Outputs[k] = parsedOpenFlangePort{ID: p.ID}
		collectContractIDs(&p.Guarantees, doc.Guarantees)
	}
	for _, fl := range raw.Flows {
		if fl.ID != "" {
			doc.Flows = append(doc.Flows, fl.ID)
		}
	}
	return doc, nil
}

func extractMarkdownFrontmatter(data []byte) ([]byte, bool, error) {
	s := strings.ReplaceAll(string(data), "\r\n", "\n")
	if !strings.HasPrefix(s, "---\n") {
		return nil, false, nil
	}
	rest := s[4:]
	end := strings.Index(rest, "\n---\n")
	if end < 0 {
		if strings.HasSuffix(rest, "\n---") {
			end = len(rest) - 4
		} else {
			return nil, false, fmt.Errorf("unterminated YAML frontmatter")
		}
	}
	return []byte(rest[:end]), true, nil
}

func collectContractIDs(node *yaml.Node, counts map[string]int) {
	if node == nil || node.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		key := node.Content[i].Value
		val := node.Content[i+1]
		switch {
		case key == "id" && val.Kind == yaml.ScalarNode && val.Value != "":
			counts[val.Value]++
		case key == "businessInvariants" && val.Kind == yaml.SequenceNode:
			for _, item := range val.Content {
				collectContractIDs(item, counts)
			}
		case val.Kind == yaml.MappingNode:
			collectContractIDs(val, counts)
		}
	}
}

func validateOpenFlangeFragmentInDoc(doc *parsedOpenFlangeDoc, kind OpenFlangeFragmentKind, id string) error {
	switch kind {
	case OpenFlangeFragmentNone:
		return nil
	case OpenFlangeFragmentSystem:
		if _, ok := doc.Systems[id]; !ok {
			return fmt.Errorf("openflange system %q not found in %s", id, doc.ID)
		}
		return nil
	case OpenFlangeFragmentPort:
		return validateOpenFlangePortFragment(doc, id)
	case OpenFlangeFragmentFlow:
		return countUniqueMatch("flow", id, doc.ID, countStringMatches(doc.Flows, id))
	case OpenFlangeFragmentGuarantee:
		return countUniqueMatch("guarantee", id, doc.ID, doc.Guarantees[id])
	case OpenFlangeFragmentExpectation:
		return countUniqueMatch("expectation", id, doc.ID, doc.Expectations[id])
	default:
		return fmt.Errorf("unsupported openflange fragment kind %q", kind)
	}
}

func validateOpenFlangePortFragment(doc *parsedOpenFlangeDoc, id string) error {
	if sysID, dir, portName, ok := parseQualifiedPort(id); ok {
		sys, exists := doc.Systems[sysID]
		if !exists {
			return fmt.Errorf("openflange port %q: system %q not found in %s", id, sysID, doc.ID)
		}
		ports := sys.Inputs
		if dir == "outputs" {
			ports = sys.Outputs
		}
		if _, exists := ports[portName]; !exists {
			return fmt.Errorf("openflange port %q not found in %s", id, doc.ID)
		}
		return nil
	}

	matches := 0
	countMap := func(m map[string]parsedOpenFlangePort) {
		for k, p := range m {
			if p.ID == id || k == id {
				matches++
			}
		}
	}
	countMap(doc.Inputs)
	countMap(doc.Outputs)
	for _, sys := range doc.Systems {
		countMap(sys.Inputs)
		countMap(sys.Outputs)
	}
	return countUniqueMatch("port", id, doc.ID, matches)
}

func parseQualifiedPort(id string) (sysID, dir, portName string, ok bool) {
	parts := strings.Split(id, ".")
	if len(parts) != 3 {
		return "", "", "", false
	}
	if parts[1] != "inputs" && parts[1] != "outputs" {
		return "", "", "", false
	}
	return parts[0], parts[1], parts[2], true
}

func countStringMatches(items []string, want string) int {
	n := 0
	for _, item := range items {
		if item == want {
			n++
		}
	}
	return n
}

func countUniqueMatch(kind, id, docID string, count int) error {
	switch count {
	case 0:
		return fmt.Errorf("openflange %s %q not found in %s", kind, id, docID)
	case 1:
		return nil
	default:
		return fmt.Errorf("ambiguous openflange %s %q in %s (%d matches)", kind, id, docID, count)
	}
}
