package lint

import "github.com/specscore/specscore-cli/pkg/effort"

// effortRuleIDs enumerates every Epic (EP-001..EP-005) and Effort (EF-001..EF-006)
// lint rule registered by Effort 003a. This checker intentionally does NOT
// implement fixer for Lifecycle transitions so `specscore spec lint --fix` can
// never silently auto-complete an Epic or Effort (E15).
var effortRuleIDs = []string{
	"epic-immutable-type", "epic-separated-state", "epic-parent-acyclic", "epic-depends-acyclic", "epic-explicit-completion",
	"effort-immutable-type", "effort-valid-type", "effort-separated-state", "effort-parent-acyclic", "effort-depends-acyclic", "effort-explicit-completion",
}

var effortDiscoverFn = effort.Discover

type effortRulesChecker struct{}

func newEffortRulesChecker() *effortRulesChecker { return &effortRulesChecker{} }

func (c *effortRulesChecker) name() string     { return "effort-immutable-type" }
func (c *effortRulesChecker) severity() string { return "error" }

func (c *effortRulesChecker) check(specRoot string) ([]Violation, error) {
	epics, err := effortDiscoverFn(specRoot, "epic")
	if err != nil {
		return nil, err
	}
	efforts, err := effortDiscoverFn(specRoot, "effort")
	if err != nil {
		return nil, err
	}
	if len(epics) == 0 && len(efforts) == 0 {
		return nil, nil
	}
	findings := effort.Validate(epics, efforts)
	violations := make([]Violation, 0, len(findings))
	for _, f := range findings {
		violations = append(violations, Violation{
			File:     f.File,
			Line:     0,
			Severity: "error",
			Rule:     f.Rule,
			Message:  f.Message,
		})
	}
	return violations, nil
}
