package runner

// Feature: cli/rehearse/formal-evidence — explicit exclusion
// (rehearse-differential formal-scenario-exclusion). A caller excludes
// scenarios by path or by tag, so a contributor without a formal toolchain can
// run everything else. Each excluded scenario is reported not-run, counted
// separately, and never passes.

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/specscore/specscore-cli/internal/rehearse/scenario"
)

// Exclusion is the set of scenarios a caller excludes from a run.
type Exclusion struct {
	// Paths are files, directories (everything under them) or globs.
	Paths []string
	// Tags are `**Tags:**` values; every formal scenario carries "formal".
	Tags []string
}

// Active reports whether anything is excluded.
func (e Exclusion) Active() bool { return len(e.Paths) > 0 || len(e.Tags) > 0 }

// Partition splits files into those to run and a not-run report for each
// excluded one, in input order. A scenario that cannot be parsed can only be
// excluded by path; otherwise it runs and reports its parse error.
func (e Exclusion) Partition(files []string) (run []string, excluded []ScenarioReport) {
	for _, file := range files {
		sc, _ := scenario.Parse(file)
		reason := e.reason(file, sc)
		if reason == "" {
			run = append(run, file)
			continue
		}
		rep := ScenarioReport{
			File:     file,
			Status:   StatusNotRun,
			Verifies: []string{},
			Bag:      map[string]string{},
			Steps:    []StepReport{},
			Detail:   reason,
		}
		if sc != nil {
			rep.Verifies = sc.Verifies
			rep.Formal = sc.Formal
		}
		excluded = append(excluded, rep)
	}
	return run, excluded
}

// reason names the exclusion that matches file, or "".
func (e Exclusion) reason(file string, sc *scenario.Scenario) string {
	abs := absPath(file)
	for _, p := range e.Paths {
		pat := absPath(p)
		if abs == pat || strings.HasPrefix(abs, pat+string(filepath.Separator)) {
			return fmt.Sprintf("not run: excluded by --exclude %s", p)
		}
		if ok, _ := filepath.Match(pat, abs); ok {
			return fmt.Sprintf("not run: excluded by --exclude %s", p)
		}
	}
	if sc == nil {
		return ""
	}
	for _, t := range e.Tags {
		if sc.HasTag(t) {
			return fmt.Sprintf("not run: excluded by --exclude-tag %s", strings.ToLower(strings.TrimSpace(t)))
		}
	}
	return ""
}

// absPath returns the cleaned absolute form of p (p itself when the working
// directory is unknown).
func absPath(p string) string {
	if abs, err := absPathFn(p); err == nil {
		return abs
	}
	return filepath.Clean(p)
}

// CountNotRun returns how many scenarios were excluded (not-run).
func CountNotRun(reports []ScenarioReport) int {
	n := 0
	for _, r := range reports {
		if r.Status == StatusNotRun {
			n++
		}
	}
	return n
}
