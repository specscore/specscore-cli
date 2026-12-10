package sourceref

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/specscore/specscore-cli/pkg/projectdef"
)

// MeaningTarget represents a parsed meaning:///{concept} or
// meaning://{host}/{org}/{repo}/{concept} reference with optional ?ref= pin.
type MeaningTarget struct {
	Host    string `json:"host,omitempty"`
	Org     string `json:"org,omitempty"`
	Repo    string `json:"repo,omitempty"`
	Concept string `json:"concept"`
	Ref     string `json:"ref,omitempty"`
}

// LocatedMeaningRef records one meaning:// URL found in Markdown text.
type LocatedMeaningRef struct {
	Raw    string         `json:"raw"`
	Line   int            `json:"line"`
	Target *MeaningTarget `json:"target,omitempty"`
	Err    error          `json:"-"`
}

// ResolvedMeaningTarget is the outcome of resolving a MeaningTarget.
type ResolvedMeaningTarget struct {
	Target           *MeaningTarget `json:"target"`
	Pin              string         `json:"pin,omitempty"`
	RepoDir          string         `json:"repo_dir,omitempty"`
	FilePath         string         `json:"file_path,omitempty"`
	Status           string         `json:"status"`
	CommitNotFetched bool           `json:"commit_not_fetched,omitempty"`
	Deprecated       bool           `json:"deprecated,omitempty"`
	Reason           string         `json:"reason,omitempty"`
}

var meaningURLRe = regexp.MustCompile(`meaning:(?://|/)[^\s<>"'` + "`" + `()\[\]]*`)

// ParseMeaningTarget parses a meaning:///{concept} or
// meaning://{host}/{org}/{repo}/{concept} URI.
func ParseMeaningTarget(raw string) (*MeaningTarget, error) {
	if !strings.HasPrefix(raw, "meaning://") {
		return nil, fmt.Errorf("invalid meaning target %q: expected meaning:// URI", raw)
	}
	rest := strings.TrimPrefix(raw, "meaning://")
	body, gitRef, fragment, err := splitReferenceParts(rest)
	if err != nil {
		return nil, err
	}
	if fragment != "" {
		return nil, fmt.Errorf("meaning reference %q must not carry a #fragment", raw)
	}
	if strings.EqualFold(strings.TrimSpace(gitRef), "HEAD") {
		return nil, fmt.Errorf("symbolic ?ref=%s is not allowed in %q; pin an immutable commit", gitRef, raw)
	}
	if strings.HasPrefix(body, "/") {
		if gitRef != "" {
			return nil, fmt.Errorf("same-repository meaning reference %q must not carry ?ref=", raw)
		}
		concept := strings.TrimPrefix(body, "/")
		if !isSafePathSegment(concept) || strings.Contains(concept, "/") {
			return nil, fmt.Errorf("invalid meaning concept id %q in %q", concept, raw)
		}
		return &MeaningTarget{Concept: concept}, nil
	}
	parts := strings.Split(body, "/")
	if len(parts) != 4 {
		return nil, fmt.Errorf("invalid cross-repo meaning target %q: expected meaning://{host}/{org}/{repo}/{concept}", raw)
	}
	for _, seg := range parts {
		if !isSafePathSegment(seg) {
			return nil, fmt.Errorf("invalid cross-repo meaning target %q: unsafe segment", raw)
		}
	}
	return &MeaningTarget{
		Host:    parts[0],
		Org:     parts[1],
		Repo:    parts[2],
		Concept: parts[3],
		Ref:     gitRef,
	}, nil
}

// IsLocal reports whether t addresses a concept in the current repository.
func (t MeaningTarget) IsLocal() bool {
	return t.Host == ""
}

// RepoIdentity returns `{host}/{org}/{repo}` for cross-repo targets.
func (t MeaningTarget) RepoIdentity() string {
	if t.Host == "" {
		return ""
	}
	return t.Host + "/" + t.Org + "/" + t.Repo
}

// Canonical returns the canonical meaning:// URI.
func (t MeaningTarget) Canonical() string {
	var b strings.Builder
	b.WriteString("meaning://")
	if t.Host != "" {
		b.WriteString(t.Host)
		b.WriteByte('/')
		b.WriteString(t.Org)
		b.WriteByte('/')
		b.WriteString(t.Repo)
	}
	b.WriteByte('/')
	b.WriteString(t.Concept)
	if t.Ref != "" {
		b.WriteString("?ref=")
		b.WriteString(t.Ref)
	}
	return b.String()
}

// ExtractMeaningURLs scans Markdown for meaning: URLs outside fenced code
// blocks, HTML comments, and inline code spans.
func ExtractMeaningURLs(markdown string) []LocatedMeaningRef {
	var out []LocatedMeaningRef
	scanMarkdownLinesSkippingCodeAndComments(markdown, func(lineNo int, cleanedLine string) {
		for _, raw := range meaningURLRe.FindAllString(cleanedLine, -1) {
			tok := strings.TrimRight(raw, ".,;:")
			target, err := ParseMeaningTarget(tok)
			out = append(out, LocatedMeaningRef{
				Raw:    tok,
				Line:   lineNo,
				Target: target,
				Err:    err,
			})
		}
	})
	return out
}

func isRootMeaningFile(rel string) bool {
	return !strings.Contains(rel, "/") && strings.HasSuffix(rel, ".meaning.yaml")
}

// ResolveMeaningTarget resolves a MeaningTarget against root *.meaning.yaml
// files in the current repo or at a pinned local checkout.
func (r *LocalResolver) ResolveMeaningTarget(t *MeaningTarget, pins []projectdef.RepoPin, opts OpenFlangeResolveOptions) (*ResolvedMeaningTarget, error) {
	if t == nil {
		return nil, fmt.Errorf("meaning target is nil")
	}

	fetched, err := r.resolveRepoDocBytes(
		t.IsLocal(),
		"meaninggraph", t.RepoIdentity(), t.Host, t.Org, t.Repo, t.Ref,
		pins, opts, collectLocalMeaningFiles, isRootMeaningFile,
	)
	if err != nil {
		return nil, err
	}
	if fetched.status != OpenFlangeStatusResolved {
		return &ResolvedMeaningTarget{
			Target:           t,
			Pin:              fetched.pinRef,
			RepoDir:          fetched.repoDir,
			Status:           fetched.status,
			CommitNotFetched: fetched.commitNotFetched,
			Reason:           fetched.reason,
		}, nil
	}

	for _, f := range fetched.files {
		concepts, parseErr := parseMeaningConcepts(f.data)
		if parseErr != nil {
			return nil, fmt.Errorf("parsing %s: %w", f.relPath, parseErr)
		}
		for _, c := range concepts {
			if c.ID == t.Concept {
				return &ResolvedMeaningTarget{
					Target:     t,
					Pin:        fetched.pinRef,
					RepoDir:    fetched.repoDir,
					FilePath:   f.relPath,
					Status:     OpenFlangeStatusResolved,
					Deprecated: c.Deprecated || strings.EqualFold(c.Status, "deprecated"),
				}, nil
			}
		}
	}
	return nil, fmt.Errorf("meaning concept %q not found", t.Concept)
}

func collectLocalMeaningFiles(repoRoot string) ([]repoDocBytes, error) {
	entries, err := os.ReadDir(repoRoot)
	if err != nil {
		return nil, err
	}
	var docs []repoDocBytes
	for _, ent := range entries {
		if ent.IsDir() || !isRootMeaningFile(ent.Name()) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(repoRoot, ent.Name()))
		if err != nil {
			return nil, err
		}
		docs = append(docs, repoDocBytes{relPath: ent.Name(), data: data})
	}
	return docs, nil
}

type rawMeaningConcept struct {
	ID         string `yaml:"id"`
	Deprecated bool   `yaml:"deprecated"`
	Status     string `yaml:"status"`
}

type rawMeaningDoc struct {
	Concepts []rawMeaningConcept `yaml:"concepts"`
}

func parseMeaningConcepts(data []byte) ([]rawMeaningConcept, error) {
	var doc rawMeaningDoc
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	return doc.Concepts, nil
}
