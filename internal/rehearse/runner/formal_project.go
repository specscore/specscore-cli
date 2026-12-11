package runner

// Feature: cli/rehearse/formal-evidence — binding a provider check output to
// the formal project configured for its scenario. A provider output names the
// project it checked (`project`, repository-relative), but that name is a
// claim: a checker run from one project can copy another's path into its
// report. Rehearse counts the output only when the claimed project is the
// scenario's formal project, as the repository's configuration says:
//
//   - the configuration is the `formal:` block (projectdef.ReadFormalConfig)
//     of the nearest SpecScore project enclosing the claimed project — the
//     specscore.yaml `code deps` reads for that project's sources;
//   - the scenario's formal project is the one `**Formal-Project:**` names, or
//     else the one configured project of the provider whose sources hold every
//     link the output's declarations claim, as `specscore:formalizes` lines
//     read by `code deps`' scanner;
//   - the claimed and the bound project are compared as directories, after
//     resolving symbolic links.
//
// No formal block, no or several holding projects, a name that is not
// configured, or a different directory leaves the check inconclusive, so it
// can never be model_proved.

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/specscore/specscore-cli/internal/rehearse/scenario"
	"github.com/specscore/specscore-cli/pkg/projectdef"
	"github.com/specscore/specscore-cli/pkg/sourceref"
)

// readFormalConfigFn reads a project's formal block (a test seam).
var readFormalConfigFn = projectdef.ReadFormalConfig

// bindFormalProject returns nil when the provider's project is the formal
// project configured for the scenario in the repository at root; named is the
// scenario's `**Formal-Project:**` ("" when it names none) and links are the
// canonical links the declarations claim. A live check and a carried-forward
// record (stillBound) bind through it alike.
func bindFormalProject(root, named, provider, project string, links []string) error {
	claimed := filepath.FromSlash(project)
	configDir := sourceref.ProjectRootFinder(root, root)(filepath.Join(claimed, "_"))
	configFile := filepath.Join(configDir, projectdef.SpecConfigFile)
	cfg, err := readFormalConfigFn(configDir)
	if cfg == nil {
		if err != nil {
			return fmt.Errorf("no formal: block in %s: %v", configFile, err)
		}
		return fmt.Errorf("no formal: block in %s", configFile)
	}
	projects := cfg.ProjectDirs(provider)
	var bound projectdef.FormalProjectDir
	if named != "" {
		dir, err := evalSymlinksFn(filepath.Join(root, filepath.FromSlash(named)))
		i := slices.IndexFunc(projects, func(p projectdef.FormalProjectDir) bool { return err == nil && p.Dir == dir })
		if i < 0 {
			return fmt.Errorf("**Formal-Project:** %q is not a %s project in the formal: block of %s", named, provider, configFile)
		}
		bound = projects[i]
	} else {
		var holders []projectdef.FormalProjectDir
		for _, p := range projects {
			if holdsLinks(p.Dir, formalProviders[provider].sourceExts, links) {
				holders = append(holders, p)
			}
		}
		switch len(holders) {
		case 0:
			return fmt.Errorf("no configured formal project in %s holds the linked declarations", configFile)
		case 1:
			bound = holders[0]
		default:
			return fmt.Errorf("%d configured formal projects in %s hold the linked declarations (%s); name one with **Formal-Project:**",
				len(holders), configFile, strings.Join(projectPaths(holders), ", "))
		}
	}
	if dir, err := evalSymlinksFn(filepath.Join(root, claimed)); err != nil || dir != bound.Dir {
		return fmt.Errorf("the provider output's project %q is not the scenario's formal project %q", project, bound.Path)
	}
	return nil
}

// stillBound reports whether a recorded model check's project is still the
// formal project its scenario binds, judged exactly as a live run binds it:
// by the scenario's current **Formal-Project:**, and the repository's current
// formal: blocks and sources. The links are the record's own (those of its
// requirement digests); a record without them binds only through a name. A
// scenario file that cannot be read or parsed names no project.
func stillBound(root, file string, recorded FormalInputs) bool {
	named := ""
	if sc, err := scenario.Parse(file); err == nil {
		named = sc.FormalProject
	}
	return bindFormalProject(root, named, recorded.Provider, recorded.Project, claimedLinks(declarationLinks(recorded.RequirementDigests))) == nil
}

// claimedLinks returns the canonical form of every link the declarations
// claim (declaration → links), parsed as a `formalizes` directive's target is.
func claimedLinks(byDecl map[string][]string) []string {
	var links []string
	for _, ls := range byDecl {
		for _, l := range ls {
			links = append(links, canonicalFormalizes(l))
		}
	}
	return links
}

// canonicalFormalizes is the canonical form of a formalizes target, or the
// link itself when it does not parse (and then matches no directive).
func canonicalFormalizes(link string) string {
	d, err := sourceref.ParseDirective("-- " + "specscore:formalizes " + link)
	if err != nil {
		return "unparsed:" + link
	}
	return d.Target.Canonical()
}

// holdsLinks reports whether the provider sources under dir carry a `formalizes` line for every link.
func holdsLinks(dir string, exts []string, links []string) bool {
	carriers := formalizesCarriers(dir, exts)
	for _, l := range links {
		if len(carriers[l]) == 0 {
			return false
		}
	}
	return len(links) > 0
}

// formalizesCarriers maps the canonical form of each `formalizes` target in
// the provider sources under dir, selected and read as code deps selects and
// reads them (sourceref.SourceFiles, ScanFiles), to the files that carry it,
// in path order.
func formalizesCarriers(dir string, exts []string) map[string][]string {
	var files []string
	for _, path := range sourceref.SourceFiles(dir) {
		if slices.Contains(exts, filepath.Ext(path)) {
			files = append(files, path)
		}
	}
	// A file the scanner cannot read contributes nothing; the rest still count.
	result, _ := sourceref.ScanFiles(files)
	carriers := map[string][]string{}
	for _, file := range files {
		for _, l := range result.Formalizes[file] {
			key := l.Target.Canonical()
			if !slices.Contains(carriers[key], file) {
				carriers[key] = append(carriers[key], file)
			}
		}
	}
	return carriers
}

// projectPaths lists the projects' configured paths.
func projectPaths(projects []projectdef.FormalProjectDir) []string {
	paths := make([]string, len(projects))
	for i, p := range projects {
		paths[i] = p.Path
	}
	return paths
}
