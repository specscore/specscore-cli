package lint

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/specscore/specscore-cli/pkg/projectdef"
	"github.com/specscore/specscore-cli/pkg/sourceref"
)

const openFlangeReferencesRule = "openflange-references"

type openFlangeReferencesChecker struct {
	projectRoot string
	offline     bool
}

func newOpenFlangeReferencesChecker(projectRoot string, offline bool) *openFlangeReferencesChecker {
	return &openFlangeReferencesChecker{projectRoot: projectRoot, offline: offline}
}

func (c *openFlangeReferencesChecker) name() string     { return openFlangeReferencesRule }
func (c *openFlangeReferencesChecker) severity() string { return "error" }

func (c *openFlangeReferencesChecker) check(specRoot string) ([]Violation, error) {
	return checkExternalSpecReferences(
		c.projectRoot,
		specRoot,
		c.offline,
		openFlangeReferencesRule,
		"openflange",
		func(cfg projectdef.SpecConfig) []projectdef.RepoPin {
			if cfg.OpenFlange == nil {
				return nil
			}
			return cfg.OpenFlange.Pins
		},
		func(resolver *sourceref.LocalResolver, pins []projectdef.RepoPin, opts sourceref.OpenFlangeResolveOptions, content string) []refCheckFinding {
			var out []refCheckFinding
			for _, ref := range sourceref.ExtractOpenFlangeURLs(content) {
				if ref.Err != nil {
					out = append(out, refCheckFinding{line: ref.Line, err: ref.Err})
					continue
				}
				res, err := resolver.ResolveOpenFlangeTarget(ref.Target, pins, opts)
				if err != nil {
					out = append(out, refCheckFinding{line: ref.Line, err: fmt.Errorf("%s: %w", ref.Raw, err)})
					continue
				}
				out = append(out, refCheckFinding{
					line:       ref.Line,
					raw:        ref.Raw,
					status:     res.Status,
					deprecated: res.Deprecated,
					reason:     res.Reason,
				})
			}
			return out
		},
	)
}

type refCheckFinding struct {
	line       int
	raw        string
	err        error
	status     string
	deprecated bool
	reason     string
}

func checkExternalSpecReferences(
	projectRoot, specRoot string,
	offline bool,
	ruleName, blockName string,
	getPins func(projectdef.SpecConfig) []projectdef.RepoPin,
	checkContent func(resolver *sourceref.LocalResolver, pins []projectdef.RepoPin, opts sourceref.OpenFlangeResolveOptions, content string) []refCheckFinding,
) ([]Violation, error) {
	resolvedProjectRoot := lintProjectRoot(projectRoot, specRoot)
	cfg, err := projectdef.ReadSpecConfig(resolvedProjectRoot)
	if err != nil {
		cfg = projectdef.SpecConfig{}
	}
	pins := getPins(cfg)

	var violations []Violation
	if pinErr := projectdef.ValidateRepoPins(blockName, pins); pinErr != nil {
		violations = append(violations, Violation{
			File:     projectdef.SpecConfigFile,
			Line:     0,
			Severity: "error",
			Rule:     ruleName,
			Message:  pinErr.Error(),
		})
	}

	resolver := sourceref.NewLocalResolver(specRoot)
	opts := sourceref.OpenFlangeResolveOptions{Offline: offline}

	walkErr := walkRefMarkdownFiles(specRoot, func(rel string, content []byte) {
		text := string(content)
		frozen := isFrozenRefArtifact(rel, text)

		for _, f := range checkContent(resolver, pins, opts, text) {
			sev := "error"
			if frozen {
				sev = "warning"
			}
			switch {
			case f.err != nil:
				violations = append(violations, Violation{
					File:     rel,
					Line:     f.line,
					Severity: sev,
					Rule:     ruleName,
					Message:  f.err.Error(),
				})
			case f.status != sourceref.OpenFlangeStatusResolved:
				if opts.Offline {
					sev = "warning"
				}
				violations = append(violations, Violation{
					File:     rel,
					Line:     f.line,
					Severity: sev,
					Rule:     ruleName,
					Message:  f.reason,
				})
			case f.deprecated:
				violations = append(violations, Violation{
					File:     rel,
					Line:     f.line,
					Severity: "warning",
					Rule:     ruleName,
					Message:  fmt.Sprintf("referenced target %s is deprecated", f.raw),
				})
			}
		}
	})
	if walkErr != nil {
		return nil, walkErr
	}
	return violations, nil
}

// walkRefMarkdownFiles visits every markdown file under specRoot, including
// _tests/ scenarios and archived/ directories, while skipping hidden and
// benchmark fixture directories.
func walkRefMarkdownFiles(specRoot string, fn func(rel string, content []byte)) error {
	return filepath.Walk(specRoot, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			name := info.Name()
			if path != specRoot && (strings.HasPrefix(name, ".") || name == reservedFeatureSubtree) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(info.Name(), ".md") {
			return nil
		}
		content, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		rel, _ := filepath.Rel(specRoot, path)
		fn(filepath.ToSlash(rel), content)
		return nil
	})
}

func isFrozenRefArtifact(relPath, content string) bool {
	base := filepath.Base(filepath.FromSlash(relPath))
	if strings.HasPrefix(relPath, "ideas/archived/") && base != "README.md" {
		return true
	}
	if strings.HasPrefix(relPath, "decisions/") && base != "README.md" {
		status := extractDecisionStatus(content)
		switch strings.ToLower(status) {
		case "approved", "superseded", "deprecated", "rejected":
			return true
		}
	}
	return false
}

func extractDecisionStatus(content string) string {
	for _, line := range strings.Split(content, "\n") {
		if k, v, ok := parseMetaLine(strings.TrimSpace(line)); ok && k == "Status" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
