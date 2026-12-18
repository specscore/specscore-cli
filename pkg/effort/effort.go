// Package effort parses, discovers, validates, and summarizes SpecsCore Epic
// and Effort artifacts under spec/epics/ and spec/efforts/.
//
// Epics and Efforts enforce the Sneat Dev domain invariants without modifying
// existing standalone Feature, Plan, or Task behavior:
//   - E5:  Immutable entity type (format URL and H1 prefix cannot drift).
//   - E6:  Optional cross-project associations (Projects, Stage).
//   - E9:  Built-in Effort types (feature, bugfix, refactor, research, migration, release, ops, other).
//   - E11: Single optional acyclic parent hierarchy.
//   - E12: Independent acyclic prerequisite dependency graph.
//   - E15: Explicit human completion (never auto-completed on child completion).
//   - E18: Separated lifecycle, execution, readiness, and attention dimensions.
//   - E24: Five-facet progress reporting with completion suggestion.
package effort

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const (
	// EpicFormatURL is the canonical SpecsCore specification URL for Epics.
	EpicFormatURL = "https://specscore.org/epic-specification"
	// EffortFormatURL is the canonical SpecsCore specification URL for Efforts.
	EffortFormatURL = "https://specscore.org/effort-specification"
)

var (
	validSlugRe = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

	validLifecycles = map[string]bool{
		"Draft":     true,
		"In Review": true,
		"Approved":  true,
		"Active":    true,
		"Paused":    true,
		"Completed": true,
		"Cancelled": true,
	}
	validExecutions = map[string]bool{
		"idle":    true,
		"queued":  true,
		"running": true,
		"waiting": true,
		"failed":  true,
	}
	validReadiness = map[string]bool{
		"ready":                    true,
		"blocked":                  true,
		"prerequisites_incomplete": true,
	}
	validAttention = map[string]bool{
		"none":            true,
		"informational":   true,
		"action_required": true,
		"critical":        true,
	}
	validEffortTypes = map[string]bool{
		"feature":   true,
		"bugfix":    true,
		"refactor":  true,
		"research":  true,
		"migration": true,
		"release":   true,
		"ops":       true,
		"other":     true,
	}
)

// Artifact represents a parsed SpecsCore Epic or Effort document.
type Artifact struct {
	Kind        string   `json:"kind"` // "epic" or "effort"
	Slug        string   `json:"slug"`
	File        string   `json:"file"`
	Format      string   `json:"format"`
	Title       string   `json:"title"`
	TitlePrefix string   `json:"title_prefix"`
	EffortType  string   `json:"type,omitempty"`
	Lifecycle   string   `json:"lifecycle"`
	Execution   string   `json:"execution"`
	Readiness   string   `json:"readiness"`
	Attention   string   `json:"attention"`
	Epic        string   `json:"epic,omitempty"`
	Parent      string   `json:"parent,omitempty"`
	DependsOn   []string `json:"depends_on,omitempty"`
	Projects    []string `json:"projects,omitempty"`
	Stage       string   `json:"stage,omitempty"`
	Date        string   `json:"date,omitempty"`
	Owner       string   `json:"owner,omitempty"`
	CompletedBy string   `json:"completed_by,omitempty"`
	CompletedAt string   `json:"completed_at,omitempty"`
}

// Finding describes one deterministic invariant violation on an Epic or Effort.
type Finding struct {
	Rule    string `json:"rule"`
	File    string `json:"file"`
	Message string `json:"message"`
}

// Progress reports five transparent facets (E24) plus completion suggestion (E15).
// It never mutates the underlying artifact lifecycle.
type Progress struct {
	Slug                string   `json:"slug"`
	ChildTotal          int      `json:"child_total"`
	ChildCompleted      int      `json:"child_completed"`
	Stage               string   `json:"stage,omitempty"`
	ActiveBlockers      []string `json:"active_blockers,omitempty"`
	VerifiedOutcomes    int      `json:"verified_outcomes"`
	NonStaleACs         int      `json:"non_stale_acs"`
	CompletionSuggested bool     `json:"completion_suggested"`
}

// Parse parses a SpecsCore Epic or Effort markdown document.
func Parse(kind, slug, relFile string, content []byte) Artifact {
	a := Artifact{
		Kind: kind,
		Slug: slug,
		File: relFile,
	}
	text := strings.ReplaceAll(string(content), "\r\n", "\n")
	body := text

	if strings.HasPrefix(text, "---\n") {
		if end := strings.Index(text[4:], "\n---\n"); end >= 0 {
			fm := text[4 : 4+end]
			for _, line := range strings.Split(fm, "\n") {
				if k, v, ok := strings.Cut(line, ":"); ok {
					if strings.TrimSpace(k) == "format" {
						a.Format = strings.Trim(strings.TrimSpace(v), `"'`)
					}
				}
			}
			body = text[4+end+5:]
		}
	}

	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if a.Title == "" && strings.HasPrefix(trimmed, "# ") {
			rawTitle := strings.TrimSpace(strings.TrimPrefix(trimmed, "# "))
			if prefix, rest, ok := strings.Cut(rawTitle, ":"); ok {
				a.TitlePrefix = strings.TrimSpace(prefix)
				a.Title = strings.TrimSpace(rest)
			} else {
				a.Title = rawTitle
			}
			continue
		}
		if strings.HasPrefix(trimmed, "**") {
			if idx := strings.Index(trimmed, ":**"); idx > 2 {
				key := strings.TrimSpace(trimmed[2:idx])
				val := cleanDash(strings.TrimSpace(trimmed[idx+3:]))
				switch key {
				case "Type":
					a.EffortType = val
				case "Lifecycle":
					a.Lifecycle = val
				case "Execution":
					a.Execution = val
				case "Readiness":
					a.Readiness = val
				case "Attention":
					a.Attention = val
				case "Epic":
					a.Epic = val
				case "Parent":
					a.Parent = val
				case "Depends on":
					a.DependsOn = splitCSV(val)
				case "Projects":
					a.Projects = splitCSV(val)
				case "Stage":
					a.Stage = val
				case "Date":
					a.Date = val
				case "Owner":
					a.Owner = val
				case "Completed by":
					a.CompletedBy = val
				case "Completed at":
					a.CompletedAt = val
				}
			}
		}
	}
	return a
}

// Discover reads all Epic or Effort documents under specRoot/<dir>/<slug>/README.md.
// Missing directories return an empty slice and nil error (standalone compatibility I3).
func Discover(specRoot, kind string) ([]Artifact, error) {
	subDir := "efforts"
	if kind == "epic" {
		subDir = "epics"
	}
	dir := filepath.Join(specRoot, subDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []Artifact
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		slug := entry.Name()
		readmePath := filepath.Join(dir, slug, "README.md")
		data, err := os.ReadFile(readmePath)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		rel := filepath.ToSlash(filepath.Join(subDir, slug, "README.md"))
		out = append(out, Parse(kind, slug, rel, data))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Slug < out[j].Slug })
	return out, nil
}

// Validate checks all SpecsCore Epic and Effort invariants (E5, E9, E11, E12, E15, E18).
func Validate(epics, efforts []Artifact) []Finding {
	var findings []Finding

	epicBySlug := make(map[string]Artifact, len(epics))
	for _, ep := range epics {
		epicBySlug[ep.Slug] = ep
	}
	effortBySlug := make(map[string]Artifact, len(efforts))
	for _, ef := range efforts {
		effortBySlug[ef.Slug] = ef
	}

	// Validate Epics (EP-001..EP-005).
	for _, ep := range epics {
		if !validSlugRe.MatchString(ep.Slug) || ep.TitlePrefix != "Epic" || strings.TrimSuffix(ep.Format, "/") != EpicFormatURL {
			findings = append(findings, Finding{
				Rule:    "epic-immutable-type",
				File:    ep.File,
				Message: fmt.Sprintf("epic %q violates immutable type/format contract (need kebab-case slug, '# Epic:' title, and format %s)", ep.Slug, EpicFormatURL),
			})
		}
		if msg := validateSeparatedState(ep); msg != "" {
			findings = append(findings, Finding{Rule: "epic-separated-state", File: ep.File, Message: msg})
		}
		if ep.Parent != "" {
			if _, ok := epicBySlug[ep.Parent]; !ok {
				findings = append(findings, Finding{
					Rule:    "epic-parent-acyclic",
					File:    ep.File,
					Message: fmt.Sprintf("epic %q parent %q does not exist", ep.Slug, ep.Parent),
				})
			} else if hasParentCycle(ep.Slug, epicBySlug) {
				findings = append(findings, Finding{
					Rule:    "epic-parent-acyclic",
					File:    ep.File,
					Message: fmt.Sprintf("epic %q participates in a parent hierarchy cycle", ep.Slug),
				})
			}
		}
		if msg := validateDeps(ep, epicBySlug, "epic"); msg != "" {
			findings = append(findings, Finding{Rule: "epic-depends-acyclic", File: ep.File, Message: msg})
		}
		if ep.Lifecycle == "Completed" && (ep.CompletedBy == "" || ep.CompletedAt == "") {
			findings = append(findings, Finding{
				Rule:    "epic-explicit-completion",
				File:    ep.File,
				Message: fmt.Sprintf("completed epic %q must record explicit '**Completed by:**' and '**Completed at:**' attribution (E15)", ep.Slug),
			})
		}
	}

	// Validate Efforts (effort-*).
	for _, ef := range efforts {
		if !validSlugRe.MatchString(ef.Slug) || ef.TitlePrefix != "Effort" || strings.TrimSuffix(ef.Format, "/") != EffortFormatURL {
			findings = append(findings, Finding{
				Rule:    "effort-immutable-type",
				File:    ef.File,
				Message: fmt.Sprintf("effort %q violates immutable type/format contract (need kebab-case slug, '# Effort:' title, and format %s)", ef.Slug, EffortFormatURL),
			})
		}
		if !validEffortTypes[ef.EffortType] {
			findings = append(findings, Finding{
				Rule:    "effort-valid-type",
				File:    ef.File,
				Message: fmt.Sprintf("effort %q has invalid **Type:** %q (expected one of: feature, bugfix, refactor, research, migration, release, ops, other)", ef.Slug, ef.EffortType),
			})
		}
		if msg := validateSeparatedState(ef); msg != "" {
			findings = append(findings, Finding{Rule: "effort-separated-state", File: ef.File, Message: msg})
		}
		if ef.Epic != "" {
			if _, ok := epicBySlug[ef.Epic]; !ok {
				findings = append(findings, Finding{
					Rule:    "effort-parent-acyclic",
					File:    ef.File,
					Message: fmt.Sprintf("effort %q references unknown epic %q", ef.Slug, ef.Epic),
				})
			}
		}
		if ef.Parent != "" {
			if _, ok := effortBySlug[ef.Parent]; !ok {
				findings = append(findings, Finding{
					Rule:    "effort-parent-acyclic",
					File:    ef.File,
					Message: fmt.Sprintf("effort %q parent %q does not exist", ef.Slug, ef.Parent),
				})
			} else if hasParentCycle(ef.Slug, effortBySlug) {
				findings = append(findings, Finding{
					Rule:    "effort-parent-acyclic",
					File:    ef.File,
					Message: fmt.Sprintf("effort %q participates in a parent hierarchy cycle", ef.Slug),
				})
			}
		}
		if msg := validateDeps(ef, effortBySlug, "effort"); msg != "" {
			findings = append(findings, Finding{Rule: "effort-depends-acyclic", File: ef.File, Message: msg})
		}
		if ef.Lifecycle == "Completed" && (ef.CompletedBy == "" || ef.CompletedAt == "") {
			findings = append(findings, Finding{
				Rule:    "effort-explicit-completion",
				File:    ef.File,
				Message: fmt.Sprintf("completed effort %q must record explicit '**Completed by:**' and '**Completed at:**' attribution (E15)", ef.Slug),
			})
		}
	}

	return findings
}

// ComputeProgress computes transparent 5-facet progress (E24) for a target Effort
// without auto-closing it (E15).
func ComputeProgress(target Artifact, allEfforts []Artifact, verifiedOutcomes, nonStaleACs int) Progress {
	bySlug := make(map[string]Artifact, len(allEfforts))
	for _, ef := range allEfforts {
		bySlug[ef.Slug] = ef
	}
	p := Progress{
		Slug:             target.Slug,
		Stage:            target.Stage,
		VerifiedOutcomes: verifiedOutcomes,
		NonStaleACs:      nonStaleACs,
	}
	for _, ef := range allEfforts {
		if ef.Parent == target.Slug {
			p.ChildTotal++
			if ef.Lifecycle == "Completed" {
				p.ChildCompleted++
			}
		}
	}
	for _, dep := range target.DependsOn {
		if d, ok := bySlug[dep]; ok && d.Lifecycle != "Completed" {
			p.ActiveBlockers = append(p.ActiveBlockers, dep)
		}
	}
	sort.Strings(p.ActiveBlockers)
	if p.ChildTotal > 0 && p.ChildCompleted == p.ChildTotal && len(p.ActiveBlockers) == 0 && target.Lifecycle != "Completed" && target.Lifecycle != "Cancelled" {
		p.CompletionSuggested = true
	}
	return p
}

func validateSeparatedState(a Artifact) string {
	var errs []string
	if !validLifecycles[a.Lifecycle] {
		errs = append(errs, fmt.Sprintf("invalid Lifecycle %q", a.Lifecycle))
	}
	if !validExecutions[a.Execution] {
		errs = append(errs, fmt.Sprintf("invalid Execution %q", a.Execution))
	}
	if !validReadiness[a.Readiness] {
		errs = append(errs, fmt.Sprintf("invalid Readiness %q", a.Readiness))
	}
	if !validAttention[a.Attention] {
		errs = append(errs, fmt.Sprintf("invalid Attention %q", a.Attention))
	}
	if len(errs) == 0 {
		return ""
	}
	return fmt.Sprintf("%s %q violates separated state dimensions (E18): %s", a.Kind, a.Slug, strings.Join(errs, "; "))
}

func hasParentCycle(start string, bySlug map[string]Artifact) bool {
	visited := map[string]bool{start: true}
	cur := bySlug[start].Parent
	for cur != "" {
		if visited[cur] {
			return true
		}
		visited[cur] = true
		next, ok := bySlug[cur]
		if !ok {
			return false
		}
		cur = next.Parent
	}
	return false
}

func validateDeps(a Artifact, bySlug map[string]Artifact, label string) string {
	for _, dep := range a.DependsOn {
		if _, ok := bySlug[dep]; !ok {
			return fmt.Sprintf("%s %q depends on unknown %s %q", label, a.Slug, label, dep)
		}
	}
	if hasDepCycle(a.Slug, bySlug) {
		return fmt.Sprintf("%s %q participates in a prerequisite dependency cycle (E12)", label, a.Slug)
	}
	return ""
}

func hasDepCycle(start string, bySlug map[string]Artifact) bool {
	visited := map[string]bool{}
	var dfs func(slug string) bool
	dfs = func(slug string) bool {
		for _, dep := range bySlug[slug].DependsOn {
			if dep == start {
				return true
			}
			if visited[dep] {
				continue
			}
			visited[dep] = true
			if _, ok := bySlug[dep]; ok && dfs(dep) {
				return true
			}
		}
		return false
	}
	return dfs(start)
}

func cleanDash(v string) string {
	if v == "—" || v == "-" {
		return ""
	}
	return v
}

func splitCSV(v string) []string {
	if v == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(v, ",") {
		p := cleanDash(strings.TrimSpace(part))
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
