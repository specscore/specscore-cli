package lint

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/specscore/specscore-cli/pkg/projectdef"
)

// formatFieldChecker enforces artifact-frontmatter-convention REQ:format-field
// and REQ:lint-format-required: every SpecsCore artifact MUST carry a `format:`
// frontmatter field whose value is the canonical spec URL for its type.
//
// It reuses docTypeTargets — the same per-type URL + walker registry the
// adherence-footer check uses — because, by REQ:footer-format-mirror, the
// footer URL and the frontmatter `format:` URL are the same URL for a type.
//
// The rule is enforced at "error" severity. The grace period
// (REQ:migration-sequencing) has ended for this repo: every artifact has been
// migrated by `specscore migrate` to carry `format:`, and the create verbs
// emit it on new artifacts.
type formatFieldChecker struct {
	projectRoot, plansDir string
	// skipPlans excludes every plan-owned docTypeTarget from check()/fix()
	// entirely, without ever reading it — see
	// adherenceFooterChecker.skipPlans for the full rationale; this checker
	// shares docTypeTargets and walkDocTarget with it.
	skipPlans bool
}

func newFormatFieldChecker(projectRoot ...string) checker {
	c := &formatFieldChecker{}
	if len(projectRoot) > 0 {
		c.projectRoot = projectRoot[0]
	}
	if len(projectRoot) > 1 {
		c.plansDir = projectRoot[1]
	}
	return c
}

// newFormatFieldCheckerSkipPlans returns a format-field checker configured
// for a configured-but-broken Plan route: see skipPlans.
func newFormatFieldCheckerSkipPlans(projectRoot string) checker {
	return &formatFieldChecker{projectRoot: projectRoot, skipPlans: true}
}

func (c *formatFieldChecker) name() string     { return "format-field" }
func (c *formatFieldChecker) severity() string { return "error" }

// routeErrorChecker implements planOwnedChecker: see linter.go's
// registerPlanOwned, the ONE place that decides which checker to register
// when Plan routing is configured but broken.
func (c *formatFieldChecker) routeErrorChecker() checker {
	return newFormatFieldCheckerSkipPlans(c.projectRoot)
}

func (c *formatFieldChecker) check(specRoot string) ([]Violation, error) {
	var violations []Violation
	for _, t := range docTypeTargets {
		target := t
		err := walkDocTarget(target, specRoot, c.plansDir, c.skipPlans, func(path string, content []byte) {
			fields, present := parseLeadingFrontmatter(content)
			got := ""
			if present {
				got = fields["format"]
			}
			if formatURLMatches(got, target.url) {
				return
			}
			relPath, _ := filepath.Rel(specRoot, path)
			if isLegacyFormatURL(got, target.url) {
				violations = append(violations, Violation{
					File:     relPath,
					Line:     0,
					Severity: "warn",
					Rule:     "format-field",
					Message:  fmt.Sprintf("frontmatter `format: %s` on %s uses legacy domain specscore.md; migrate to %q (run `specscore spec lint --fix`)", got, target.description, target.url),
				})
				return
			}
			var msg string
			if got == "" {
				msg = fmt.Sprintf("missing required frontmatter field `format: %s` on %s", target.url, target.description) + migrateHint
			} else {
				msg = fmt.Sprintf("frontmatter `format: %s` on %s does not match the canonical URL %q", got, target.description, target.url) + migrateHint
			}
			violations = append(violations, Violation{
				File:     relPath,
				Line:     0,
				Severity: "error",
				Rule:     "format-field",
				Message:  msg,
			})
		})
		if err != nil {
			return nil, err
		}
	}
	return violations, nil
}

// fix rewrites legacy specscore.md format URLs in leading frontmatter (and
// legacy lesson occurrence schema / specscore.yaml header URLs) to the
// canonical specscore.org domain in-place. Missing frontmatter is left to
// `specscore migrate`.
func (c *formatFieldChecker) fix(specRoot string) error {
	for _, t := range docTypeTargets {
		target := t
		var writeErr error
		err := walkDocTarget(target, specRoot, c.plansDir, c.skipPlans, func(path string, content []byte) {
			if writeErr != nil {
				return
			}
			updated := content
			fields, present := parseLeadingFrontmatter(updated)
			if present && isLegacyFormatURL(fields["format"], target.url) {
				updated = ensureFrontmatter(updated, [][2]string{{"format", target.url}})
			}
			if footer := extractFooterURL(updated); isLegacyFormatURL(footer, target.url) {
				updated = replaceLastSpecURL(updated, target.url)
			}
			updated = rewriteLegacyLessonSchemaURL(updated)
			if !bytes.Equal(updated, content) {
				if err := writeLintFile(c.projectRoot, specRoot, path, content, updated, 0o644); err != nil {
					writeErr = err
				}
			}
		})
		if err != nil {
			return err
		}
		if writeErr != nil {
			return writeErr
		}
	}
	return rewriteLegacySpecConfigHeader(c.projectRoot, specRoot)
}

const (
	canonicalDomainPrefix = "https://specscore.org/"
	legacyDomainPrefix    = "https://specscore.md/"
	canonicalLessonSchema = "https://specscore.org/new/lesson-occurrence.schema.json"
	legacyLessonSchema    = "https://specscore.md/new/lesson-occurrence.schema.json"
)

func legacyFormatURL(canonical string) string {
	if strings.HasPrefix(canonical, canonicalDomainPrefix) {
		return legacyDomainPrefix + strings.TrimPrefix(canonical, canonicalDomainPrefix)
	}
	return canonical
}

// isLegacyFormatURL reports whether got is the legacy specscore.md equivalent
// of canonical want (trailing slash optional).
func isLegacyFormatURL(got, want string) bool {
	if got == "" {
		return false
	}
	legacy := legacyFormatURL(want)
	if legacy == want {
		return false
	}
	return formatURLMatches(got, legacy)
}

func rewriteLegacyLessonSchemaURL(content []byte) []byte {
	if !bytes.Contains(content, []byte(legacyLessonSchema)) {
		return content
	}
	return bytes.ReplaceAll(content, []byte(legacyLessonSchema), []byte(canonicalLessonSchema))
}

func rewriteLegacySpecConfigHeader(projectRoot, specRoot string) error {
	root := lintProjectRoot(projectRoot, specRoot)
	if root == "" {
		return nil
	}
	cfgPath := filepath.Join(root, projectdef.SpecConfigFile)
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		return nil
	}
	updated, changed := replaceLegacySpecConfigHeaderLine(data)
	if !changed {
		return nil
	}
	return writeLintFile(projectRoot, specRoot, cfgPath, data, updated, 0o644)
}

func replaceLegacySpecConfigHeaderLine(data []byte) ([]byte, bool) {
	idx := bytes.IndexByte(data, '\n')
	var line []byte
	var rest []byte
	if idx < 0 {
		line = data
	} else {
		line = data[:idx]
		rest = data[idx:]
	}
	cr := ""
	if bytes.HasSuffix(line, []byte("\r")) {
		cr = "\r"
		line = bytes.TrimSuffix(line, []byte("\r"))
	}
	s := string(line)
	if s != projectdef.LegacyDomainSchemaHeader && s != projectdef.LegacySchemaHeader && s != projectdef.LegacyCaseSchemaHeader {
		return data, false
	}
	out := make([]byte, 0, len(projectdef.SchemaHeader)+len(cr)+len(rest))
	out = append(out, projectdef.SchemaHeader...)
	out = append(out, cr...)
	out = append(out, rest...)
	return out, true
}

// formatURLMatches reports whether got equals want, tolerating an optional
// trailing slash on either side (per adherence-footer REQ:trailing-slash). An
// empty got never matches a (non-empty) canonical want.
func formatURLMatches(got, want string) bool {
	return strings.TrimSuffix(got, "/") == strings.TrimSuffix(want, "/")
}
