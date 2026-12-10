package lint

import (
	"fmt"

	"github.com/specscore/specscore-cli/pkg/projectdef"
	"github.com/specscore/specscore-cli/pkg/sourceref"
)

const meaningReferencesRule = "meaning-references"

type meaningReferencesChecker struct {
	projectRoot string
	offline     bool
}

func newMeaningReferencesChecker(projectRoot string, offline bool) *meaningReferencesChecker {
	return &meaningReferencesChecker{projectRoot: projectRoot, offline: offline}
}

func (c *meaningReferencesChecker) name() string     { return meaningReferencesRule }
func (c *meaningReferencesChecker) severity() string { return "error" }

func (c *meaningReferencesChecker) check(specRoot string) ([]Violation, error) {
	return checkExternalSpecReferences(
		c.projectRoot,
		specRoot,
		c.offline,
		meaningReferencesRule,
		"meaninggraph",
		func(cfg projectdef.SpecConfig) []projectdef.RepoPin {
			if cfg.MeaningGraph == nil {
				return nil
			}
			return cfg.MeaningGraph.Pins
		},
		func(resolver *sourceref.LocalResolver, pins []projectdef.RepoPin, opts sourceref.OpenFlangeResolveOptions, content string) []refCheckFinding {
			var out []refCheckFinding
			for _, ref := range sourceref.ExtractMeaningURLs(content) {
				if ref.Err != nil {
					out = append(out, refCheckFinding{line: ref.Line, err: ref.Err})
					continue
				}
				res, err := resolver.ResolveMeaningTarget(ref.Target, pins, opts)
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
