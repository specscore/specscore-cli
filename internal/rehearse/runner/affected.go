package runner

import (
	jsonv1 "encoding/json"
	jsonv2 "encoding/json/v2"
	"path/filepath"
	"strings"

	"github.com/specscore/specscore-cli/internal/rehearse/scenario"
	"github.com/specscore/specscore-cli/pkg/exitcode"
)

// ImpactNodeRef mirrors codegrapher intelligence.NodeRef JSON fields without
// importing codegrapher or spawning subprocesses.
type ImpactNodeRef struct {
	ID            string `json:"id"`
	Kind          string `json:"kind"`
	Name          string `json:"name"`
	QualifiedName string `json:"qualifiedName,omitempty"`
	FilePath      string `json:"filePath"`
}

// ImpactFinding mirrors codegrapher openflange.CompatibilityFinding JSON fields.
type ImpactFinding struct {
	ID           string `json:"id"`
	Edge         string `json:"edge"`
	ProducerNode string `json:"producerNode"`
	ConsumerNode string `json:"consumerNode"`
	Message      string `json:"message"`
}

// ImpactLevels mirrors codegrapher intelligence.SemanticChangeLevels JSON fields.
type ImpactLevels struct {
	Syntactic   []string        `json:"syntactic,omitempty"`
	Structural  []ImpactNodeRef `json:"structural,omitempty"`
	Contractual []ImpactFinding `json:"contractual,omitempty"`
	Behavioral  []ImpactNodeRef `json:"behavioral,omitempty"`
	Meaning     []ImpactNodeRef `json:"meaning,omitempty"`
}

// ChangeImpact mirrors the JSON output of `codegrapher intel impact --format json`.
type ChangeImpact struct {
	Target        string          `json:"target"`
	TotalAffected int             `json:"totalAffected"`
	AffectedNodes []ImpactNodeRef `json:"affectedNodes,omitempty"`
	AffectedFiles []string        `json:"affectedFiles,omitempty"`
	AffectedTests []ImpactNodeRef `json:"affectedTests,omitempty"`
	Levels        ImpactLevels    `json:"levels"`
}

// LoadImpactFile reads and validates a decoupled codegrapher impact JSON file.
// Missing or malformed files fail closed with an InvalidArgs error (exit 2).
func LoadImpactFile(path string) (ChangeImpact, error) {
	data, err := osReadFileFn(path)
	if err != nil {
		return ChangeImpact{}, exitcode.InvalidArgsErrorf("reading impact file %q: %v", path, err)
	}
	var impact ChangeImpact
	if err := jsonv2.Unmarshal(data, &impact, jsonv1.DefaultOptionsV1()); err != nil {
		return ChangeImpact{}, exitcode.InvalidArgsErrorf("parsing impact file %q: %v", path, err)
	}
	if !hasImpactContent(impact) {
		return ChangeImpact{}, exitcode.InvalidArgsErrorf("invalid impact file %q: missing target and affected entries", path)
	}
	return impact, nil
}

func hasImpactContent(impact ChangeImpact) bool {
	return strings.TrimSpace(impact.Target) != "" ||
		len(impact.AffectedFiles) > 0 ||
		len(impact.AffectedNodes) > 0 ||
		len(impact.AffectedTests) > 0 ||
		len(impact.Levels.Syntactic) > 0 ||
		len(impact.Levels.Structural) > 0 ||
		len(impact.Levels.Contractual) > 0 ||
		len(impact.Levels.Behavioral) > 0 ||
		len(impact.Levels.Meaning) > 0
}

type impactMatchers struct {
	files        map[string]bool
	featureSlugs map[string]bool
	acRefs       map[string]bool
	tokens       []string
}

func buildImpactMatchers(impact ChangeImpact, repoRoot string) impactMatchers {
	m := impactMatchers{
		files:        map[string]bool{},
		featureSlugs: map[string]bool{},
		acRefs:       map[string]bool{},
	}
	seenToken := map[string]bool{}
	addToken := func(tok string) {
		tok = strings.TrimSpace(tok)
		if tok == "" || seenToken[tok] {
			return
		}
		seenToken[tok] = true
		m.tokens = append(m.tokens, tok)
	}
	addSpecRef := func(ref string) {
		ref = strings.TrimSpace(ref)
		if ref == "" {
			return
		}
		if strings.Contains(ref, "#ac:") {
			m.acRefs[ref] = true
			if slug, _, ok := strings.Cut(ref, "#ac:"); ok && slug != "" {
				m.featureSlugs[slug] = true
			}
			return
		}
		if slug, _, ok := strings.Cut(ref, "#req:"); ok && slug != "" {
			m.featureSlugs[slug] = true
		}
	}
	addFile := func(p string) {
		norm := normalizeImpactPath(p, repoRoot)
		if norm == "" {
			return
		}
		m.files[norm] = true
		if slug := extractFeatureSlug(norm); slug != "" {
			m.featureSlugs[slug] = true
		}
	}
	addNode := func(n ImpactNodeRef) {
		addFile(n.FilePath)
		addSpecRef(n.ID)
		addSpecRef(n.Name)
		addSpecRef(n.QualifiedName)
		addToken(n.ID)
		addToken(n.Name)
		addToken(n.QualifiedName)
	}

	addSpecRef(impact.Target)
	addFile(impact.Target)
	addToken(impact.Target)
	for _, f := range impact.AffectedFiles {
		addFile(f)
		addToken(normalizeImpactPath(f, repoRoot))
	}
	for _, f := range impact.Levels.Syntactic {
		addFile(f)
		addToken(normalizeImpactPath(f, repoRoot))
	}
	for _, list := range [][]ImpactNodeRef{
		impact.AffectedNodes,
		impact.AffectedTests,
		impact.Levels.Structural,
		impact.Levels.Behavioral,
		impact.Levels.Meaning,
	} {
		for _, n := range list {
			addNode(n)
		}
	}
	for _, c := range impact.Levels.Contractual {
		addToken(c.Edge)
		addToken(c.ProducerNode)
		addToken(c.ConsumerNode)
	}
	return m
}

// FilterAffectedScenarios filters candidate scenario files down to those matching
// any affected spec/AC, file, symbol, or flow reference in impact.
func FilterAffectedScenarios(files []string, impact ChangeImpact, repoRoot string) []string {
	m := buildImpactMatchers(impact, repoRoot)
	var matched []string
	for _, file := range files {
		if scenarioMatchesImpact(file, m, repoRoot) {
			matched = append(matched, file)
		}
	}
	return matched
}

func scenarioMatchesImpact(file string, m impactMatchers, repoRoot string) bool {
	rel := normalizeImpactPath(file, repoRoot)
	if m.files[rel] || m.files[filepath.ToSlash(file)] {
		return true
	}
	if slug := extractFeatureSlug(rel); slug != "" && m.featureSlugs[slug] {
		return true
	}
	data, err := osReadFileFn(file)
	if err != nil {
		return false
	}
	sc, err := scenario.ParseBytes(file, data)
	if err == nil {
		for _, v := range sc.Verifies {
			if m.acRefs[v] {
				return true
			}
			if slug, _, ok := strings.Cut(v, "#ac:"); ok && m.featureSlugs[slug] {
				return true
			}
		}
	}
	text := string(data)
	for _, tok := range m.tokens {
		if strings.Contains(text, tok) {
			return true
		}
	}
	return false
}

func normalizeImpactPath(p, repoRoot string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if repoRoot != "" && filepath.IsAbs(p) {
		rel, err := filepath.Rel(repoRoot, p)
		if err != nil || strings.HasPrefix(rel, "..") {
			if evalP, errP := filepath.EvalSymlinks(p); errP == nil {
				if evalR, errR := filepath.EvalSymlinks(repoRoot); errR == nil {
					if relEval, errRel := filepath.Rel(evalR, evalP); errRel == nil {
						rel = relEval
						err = nil
					}
				}
			}
		}
		if err == nil && !strings.HasPrefix(rel, "..") {
			p = rel
		}
	}
	p = filepath.ToSlash(filepath.Clean(p))
	return strings.TrimPrefix(p, "./")
}

func extractFeatureSlug(slashPath string) string {
	const prefix = "spec/features/"
	idx := strings.Index(slashPath, prefix)
	if idx < 0 {
		return ""
	}
	rest := slashPath[idx+len(prefix):]
	if testsIdx := strings.Index(rest, "/_tests/"); testsIdx > 0 {
		return rest[:testsIdx]
	}
	if strings.HasSuffix(rest, "/README.md") {
		return strings.TrimSuffix(rest, "/README.md")
	}
	return ""
}
