package runner

// Requirement text in formal staleness (formal-specifications
// invalidation-rules, row "requirement text changes": statement approval
// re-confirm, fidelity review invalid, proof and conformance unaffected).

import (
	jsonv1 "encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/specscore/specscore-cli/internal/rehearse/scenario"
	"github.com/specscore/specscore-cli/pkg/sourceref"
)

const (
	reqReserve = "https://specscore.org/github.com/acme/wallet/spec/features/wallet#req:reserve"
	reqCashOut = "https://specscore.org/github.com/acme/wallet/spec/features/wallet#req:cash-out"
	walletSpec = "# Feature: wallet\n\n**Status:** Approved\n\n## Requirements\n\n" +
		"#### REQ: reserve\n\nReserving never overdraws the paid balance.\n\n" +
		"#### REQ: cash-out\n\nA cash-out forfeits the bonus.\n\n" +
		"#### REQ: unlinked\n\nNo proposition formalizes this.\n\n" +
		"## Acceptance Criteria\n\n" +
		"### AC: reserve-holds\n\n**Requirements:** wallet#req:reserve\n\nGiven a balance, a reservation holds.\n\n" +
		"#### Notes\n\nA nested heading belongs to the AC.\n\n" +
		"### AC: legacy (verifies wallet#req:reserve)\n\nGrandfathered heading.\n"
)

// reqTextRepo builds a repository whose origin names github.com/acme/wallet,
// with a Lean project at its root and the wallet Feature the fixture's
// declarations formalize, and records a model check of it. It returns the
// root and the persisted form of that run's report.
func reqTextRepo(t *testing.T, extraLinks ...string) (string, RunReport) {
	t.Helper()
	root := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", "git@github.com:acme/wallet.git"}} {
		if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	makeLeanProject(t, root, ".")
	leanLinks(t, root, "WalletLinks.lean", append([]string{reqReserve, reqCashOut}, extraLinks...)...)
	writeFile(t, filepath.Join(root, "spec", "features", "wallet", "README.md"), walletSpec)
	writeFile(t, filepath.Join(root, "go", "a.go"), "package a\n")
	gitAt(t, root, "c1")
	check := walletCheck(t, extraLinks...)
	// A person approved the check, its requirement text included.
	approve(t, root, ".", check, true)
	rep, status := runModel(t, check, root, RunOptions{Dir: root, GitSHA: "c1", ProvenanceResolved: true}, StatusPass)
	if status != StatusPass || rep.ModelEvidence == nil {
		t.Fatalf("model check: %s %+v", status, rep)
	}
	rep.File, rep.Formal = filepath.Join(root, "m.md"), "model"
	conf := ScenarioReport{File: filepath.Join(root, "c.md"), Formal: "conformance", Status: StatusPass,
		ConformanceEvidence: &ConformanceEvidence{Commit: "c1", Result: "pass", Implementation: ConformanceSubject{Paths: []string{"go"}}}}
	conf.ConformanceEvidence.Inputs = rep.ModelEvidence.Inputs
	conf.ConformanceEvidence.Inputs.ImplementationDigest = implementationDigest(root, []string{"go"}, "c1", false)
	// Round-trip through JSON, as a persisted --report-out report is read.
	return root, roundTrip(t, RunReport{Scenarios: []ScenarioReport{rep, conf}})
}

// walletCheck is the passing provider output with the first declaration
// formalizing reqReserve, reqCashOut and extraLinks, and every other one
// reqReserve.
func walletCheck(t *testing.T, extraLinks ...string) []byte {
	t.Helper()
	return mutateJSON(t, readFixture(t, fixturePass), func(m map[string]any) {
		for _, d := range m["declarations"].([]any) {
			d.(map[string]any)["formalizes"] = []any{reqReserve}
		}
		first := []any{reqReserve, reqCashOut}
		for _, l := range extraLinks {
			first = append(first, l)
		}
		firstDecl(m)["formalizes"] = first
	})
}

// approve writes the approval record for check (a provider output) at
// root/project/formal-approvals.json, as the Lean checker's --write-approvals
// writes it, and, when withDigests, each declaration's requirement digests
// as the record holds them after `specscore rehearse requirement-digests`.
func approve(t *testing.T, root, project string, check []byte, withDigests bool) {
	t.Helper()
	approveAt(t, filepath.Join(root, filepath.FromSlash(project), "formal-approvals.json"), root, project, check, withDigests)
}

// approveAt writes that approval record at path, which may lie outside the
// repository (the reusable workflow's /trusted copy).
func approveAt(t *testing.T, path, root, project string, check []byte, withDigests bool) {
	t.Helper()
	var out struct {
		Declarations []struct {
			Declaration, Fingerprint, Model, Statement string
			Formalizes                                 []string
		}
	}
	if err := jsonv1.Unmarshal(check, &out); err != nil {
		t.Fatal(err)
	}
	links := map[string][]string{}
	for _, d := range out.Declarations {
		links[d.Declaration] = d.Formalizes
	}
	digests := requirementDigests(root, "lean4", project, links)
	approved := map[string]any{}
	for _, d := range out.Declarations {
		e := map[string]any{"fingerprint": d.Fingerprint, "statement": d.Statement, "model": d.Model, "formalizes": d.Formalizes}
		if withDigests {
			e["requirement_digests"] = digests[d.Declaration]
		}
		approved[d.Declaration] = e
	}
	data, err := jsonv1.MarshalIndent(map[string]any{"digest": "sha256-structural-1", "toolchain": "4.36.0", "approved": approved}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, string(data)+"\n")
}

func roundTrip(t *testing.T, rep RunReport) RunReport {
	t.Helper()
	data, err := jsonv1.Marshal(rep)
	if err != nil {
		t.Fatal(err)
	}
	var out RunReport
	if err := jsonv1.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// judgeReqText judges the prior report's model and conformance records
// against the current tree and returns each staleness as JSON.
func judgeReqText(t *testing.T, root string, prior RunReport) (model, conformance map[string]any) {
	t.Helper()
	got := []ScenarioReport{{File: filepath.Join(root, "m.md"), Status: StatusNotRun}, {File: filepath.Join(root, "c.md"), Status: StatusNotRun}}
	AttachPriorEvidence(got, prior, root, nil)
	decode := func(st FormalStaleness) map[string]any {
		data, err := jsonv1.Marshal(st)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := jsonv1.Unmarshal(data, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	return decode(got[0].PriorEvidence[0].Staleness), decode(got[1].PriorEvidence[0].Staleness)
}

func editSpec(t *testing.T, root, from, to string) {
	t.Helper()
	path := filepath.Join(root, "spec", "features", "wallet", "README.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), from) {
		t.Fatalf("spec has no %q", from)
	}
	writeFile(t, path, strings.Replace(string(data), from, to, 1))
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:model-proved-derived-not-supplied — a model record holds, per declaration, a digest of each formalized REQ's text
func TestReqTextRecordedPerDeclaration(t *testing.T) {
	_, prior := reqTextRepo(t)
	data, err := jsonv1.Marshal(prior.Scenarios[0].ModelEvidence.Inputs)
	if err != nil {
		t.Fatal(err)
	}
	var in struct {
		RequirementDigests map[string]map[string]string `json:"requirement_digests"`
	}
	if err := jsonv1.Unmarshal(data, &in); err != nil {
		t.Fatal(err)
	}
	first := in.RequirementDigests["Wallet.Credits.cashOut_forfeits_bonus"]
	if len(in.RequirementDigests) != 10 || len(first) != 2 || !strings.HasPrefix(first[reqReserve], "sha256:") ||
		!strings.HasPrefix(first[reqCashOut], "sha256:") || first[reqReserve] == first[reqCashOut] {
		t.Fatalf("requirement digests: %s", data)
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:stale-evidence-shown-stale — unchanged requirement text (an unlinked REQ edited, whitespace and line endings changed) leaves statement approval current
func TestReqTextUnchanged(t *testing.T) {
	root, prior := reqTextRepo(t)
	editSpec(t, root, "No proposition formalizes this.", "Edited, but nothing formalizes it.")
	editSpec(t, root, "A cash-out forfeits the bonus.\n", "A cash-out forfeits the bonus.   \r\n\n")
	model, conf := judgeReqText(t, root, prior)
	if model["status"] != FormalCurrent || model["statement_approval"] != FormalCurrent || conf["status"] != FormalCurrent {
		t.Fatalf("unchanged requirement text: model %v conformance %v", model, conf)
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:stale-evidence-shown-stale — a changed REQ text asks for statement approval to be re-confirmed; the proof and conformance stay current
func TestReqTextChanged(t *testing.T) {
	root, prior := reqTextRepo(t)
	editSpec(t, root, "Reserving never overdraws the paid balance.", "Reserving may overdraw by one cent.")
	model, conf := judgeReqText(t, root, prior)
	if model["status"] != FormalCurrent || model["statement_approval"] != ApprovalReconfirm ||
		!strings.Contains(jsonString(t, model["changes"]), ChangeRequirementText) || conf["status"] != FormalCurrent ||
		conf["statement_approval"] != nil || conf["changes"] != nil {
		t.Fatalf("changed requirement text: model %v conformance %v", model, conf)
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:stale-evidence-shown-stale — a deleted REQ asks for statement approval to be re-confirmed
func TestReqTextDeleted(t *testing.T) {
	root, prior := reqTextRepo(t)
	editSpec(t, root, "#### REQ: cash-out\n\nA cash-out forfeits the bonus.\n\n", "")
	model, _ := judgeReqText(t, root, prior)
	if model["status"] != FormalCurrent || model["statement_approval"] != ApprovalReconfirm {
		t.Fatalf("deleted requirement: %v", model)
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:stale-evidence-shown-stale — a record written before requirement digests existed is unknown for statement approval, never current
func TestReqTextOlderRecord(t *testing.T) {
	root, prior := reqTextRepo(t)
	data, err := jsonv1.Marshal(prior)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := jsonv1.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	inputs := raw["scenarios"].([]any)[0].(map[string]any)["model_evidence"].(map[string]any)["inputs"].(map[string]any)
	delete(inputs, "requirement_digests")
	older, _ := jsonv1.Marshal(raw)
	var old RunReport
	if err := jsonv1.Unmarshal(older, &old); err != nil {
		t.Fatal(err)
	}
	// Without its links the older record binds only through a name: unnamed
	// it is stale, named it is current but its statements need reconfirming.
	model, _ := judgeReqText(t, root, old)
	if model["status"] != FormalStale || model["reason"] != "formal_project_not_bound" {
		t.Fatalf("older record, unnamed: %v", model)
	}
	scenarioFile(t, root, ".")
	model, _ = judgeReqText(t, root, old)
	if model["status"] != FormalCurrent || model["statement_approval"] != ApprovalReconfirm {
		t.Fatalf("older record, named: %v", model)
	}
}

func jsonString(t *testing.T, v any) string {
	t.Helper()
	data, err := jsonv1.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestRequirementSectionParsing(t *testing.T) {
	content := "# F\r\n\n### AC: pay\n\n**Requirements:** f#req:r\n\n" +
		"```go\n#### REQ: r\n## not a heading\n````\n\n" +
		"<!--\n## commented\n-->\n<!-- one line -->\nend of pay   \n\n### AC: other\n\n#### REQ: r\n\nbody\n"
	if got, ok := requirementSection(content, "ac:pay"); !ok || !strings.HasPrefix(got, "### AC: pay\n") ||
		!strings.HasSuffix(got, "end of pay") || !strings.Contains(got, "## not a heading") || !strings.Contains(got, "## commented") {
		t.Fatalf("AC section: %q %v", got, ok)
	}
	if got, ok := requirementSection(content, "REQ:r"); !ok || got != "#### REQ: r\n\nbody" {
		t.Fatalf("REQ section outside the fence: %q %v", got, ok)
	}
	for _, fragment := range []string{"", "req", "x:r", "req:missing", "ac:missing"} {
		if _, ok := requirementSection(content, fragment); ok {
			t.Errorf("fragment %q resolved", fragment)
		}
	}
}

func TestRequirementDigestResolution(t *testing.T) {
	root, _ := reqTextRepo(t)
	// A Feature citation without a REQ or AC names no section.
	whole, err := sourceref.ParseReference("specscore:feature/wallet")
	if err != nil {
		t.Fatal(err)
	}
	if d := requirementDigest(sourceref.NewLocalResolver(filepath.Join(root, "spec")), whole); d != "" {
		t.Fatalf("a whole Feature has a digest: %q", d)
	}
	if got := requirementDigests(root, "lean4", ".", nil); len(got) != 0 {
		t.Fatalf("no links: %v", got)
	}
	// A project outside the repository carries no link.
	outside := requirementDigests(root, "lean4", "../elsewhere", map[string][]string{"d": {reqReserve}})
	if outside["d"][reqReserve] != "" {
		t.Fatalf("project outside the repository: %v", outside)
	}
	// A link no source carries is unknown, though its REQ exists.
	if d := requirementDigests(root, "lean4", ".", map[string][]string{"d": {reqReserve + "x"}}); d["d"][reqReserve+"x"] != "" {
		t.Fatalf("uncarried link: %v", d)
	}
	leanLinks(t, root, "More.lean", "feature/wallet#req:reserve", "https://specscore.org/x",
		"https://specscore.org/github.com/acme/wallet/spec/features/wallet",
		"https://specscore.org/github.com/acme/wallet/spec/features/wallet#req:gone")
	digests := requirementDigests(root, "lean4", ".", map[string][]string{"d": {
		reqReserve,
		"feature/wallet#req:reserve",
		"https://specscore.org/x",
		"https://specscore.org/github.com/acme/wallet/spec/features/wallet",
		"https://specscore.org/github.com/acme/wallet/spec/features/wallet#req:gone",
	}})["d"]
	if digests[reqReserve] == "" || digests["feature/wallet#req:reserve"] != digests[reqReserve] {
		t.Fatalf("a short link names the same REQ: %v", digests)
	}
	for _, link := range []string{"https://specscore.org/x", "https://specscore.org/github.com/acme/wallet/spec/features/wallet",
		"https://specscore.org/github.com/acme/wallet/spec/features/wallet#req:gone"} {
		if digests[link] != "" {
			t.Errorf("%s resolved: %q", link, digests[link])
		}
	}
	if _, missing := requirementTextStatus(map[string]map[string]string{"d": {"l": ""}}, map[string]map[string]string{"d": {"l": ""}}); !missing {
		t.Fatal("an unknown approved digest is never current")
	}
}

// recordFirstDigests records a model check whose first declaration formalizes
// links, run for the scenario file, and returns that declaration's digests as
// the persisted record holds them.
func recordFirstDigests(t *testing.T, root, file string, links ...string) map[string]string {
	t.Helper()
	work := t.TempDir()
	check := mutateJSON(t, readFixture(t, fixturePass), func(m map[string]any) {
		for _, d := range m["declarations"].([]any) {
			d.(map[string]any)["formalizes"] = []any{links[0]}
		}
		ls := make([]any, len(links))
		for i, l := range links {
			ls[i] = l
		}
		firstDecl(m)["formalizes"] = ls
	})
	writeFile(t, filepath.Join(work, "check.json"), string(check))
	sc := &scenario.Scenario{Formal: scenario.FormalModel, EvidenceOutput: "check.json"}
	var rep ScenarioReport
	applyFormalEvidence(&rep, sc, formalRun{file: file, workDir: work, opts: RunOptions{Dir: root, GitSHA: "c1", ProvenanceResolved: true}}, StatusPass)
	if rep.ModelEvidence == nil {
		t.Fatalf("no model record: %+v", rep)
	}
	var in struct {
		RequirementDigests map[string]map[string]string `json:"requirement_digests"`
	}
	if err := jsonv1.Unmarshal([]byte(jsonString(t, rep.ModelEvidence.Inputs)), &in); err != nil {
		t.Fatal(err)
	}
	return in.RequirementDigests["Wallet.Credits.cashOut_forfeits_bonus"]
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:stale-evidence-shown-stale — a deeper sub-heading belongs to the REQ or AC section it sits in (review 1)
func TestReqTextSectionKeepsDeeperHeadings(t *testing.T) {
	content := "#### REQ: reserve\n\nA reservation deducts spendable units.\n\n##### Edge cases\n\nZero-unit reservations are rejected.\n\n#### REQ: next\n"
	got, ok := requirementSection(content, "req:reserve")
	if !ok || !strings.HasSuffix(got, "Zero-unit reservations are rejected.") {
		t.Fatalf("REQ section: %q", got)
	}
	ac, ok := requirementSection(walletSpec, "ac:reserve-holds")
	if !ok || !strings.HasSuffix(ac, "A nested heading belongs to the AC.") {
		t.Fatalf("AC section: %q", ac)
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:stale-evidence-shown-stale — fences and HTML comments are read as anchor validation reads them (review 2, minor 1)
func TestReqTextMarkdownScanning(t *testing.T) {
	for name, c := range map[string]struct{ content, fragment, want string }{
		"mid-line comment hides a heading": {
			"#### REQ: other\n\nNote <!--\n#### REQ: reserve\n\nOld draft.\n-->\n\n#### REQ: reserve\n\nReal requirement text.\n",
			"req:reserve", "#### REQ: reserve\n\nReal requirement text.",
		},
		"mid-line comment inside a section": {
			"#### REQ: reserve\n\nFirst rule. <!--\n## TODO\n-->\n\nSecond rule.\n",
			"req:reserve", "#### REQ: reserve\n\nFirst rule. <!--\n## TODO\n-->\n\nSecond rule.",
		},
		"inline code span is no fence": {
			"#### REQ: reserve\n\n```reserve``` never overdraws.\n\n#### REQ: cash-out\n\nForfeits.\n",
			"req:reserve", "#### REQ: reserve\n\n```reserve``` never overdraws.",
		},
		"indented code opens no fence": {
			"#### REQ: reserve\n\n    ```\n\n#### REQ: cash-out\n\nForfeits.\n",
			"req:cash-out", "#### REQ: cash-out\n\nForfeits.",
		},
	} {
		if got, ok := requirementSection(c.content, c.fragment); !ok || got != c.want {
			t.Errorf("%s: %q %v", name, got, ok)
		}
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:stale-evidence-shown-stale — links resolve in the SpecScore project nearest the formal project, as code deps resolves them from its Lean files: a canonical URL in a monorepo without a root config, and a nested project's short link (reviews 3 and #265 major 2)
func TestReqTextNearestProject(t *testing.T) {
	root := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", "git@github.com:acme/mono.git"}} {
		if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	writeFile(t, filepath.Join(root, "services", "wallet", "specscore.yaml"), "project:\n  title: wallet\n")
	writeFile(t, filepath.Join(root, "services", "wallet", "spec", "features", "credit-wallet", "README.md"),
		"# Feature: credit-wallet\n\n## Requirements\n\n#### REQ: paid-first\n\nPaid credits go first.\n")
	canonical := "https://specscore.org/github.com/acme/mono/services/wallet/spec/features/credit-wallet#req:paid-first"
	short := "feature/credit-wallet#req:paid-first"
	for _, dir := range []string{"services/wallet/model", "models"} {
		leanLinks(t, filepath.Join(root, filepath.FromSlash(dir)), "Links.lean", canonical, short)
	}
	links := map[string][]string{"d": {canonical, short}}
	nested := requirementDigests(root, "lean4", "services/wallet/model", links)["d"]
	if nested[canonical] == "" || nested[short] != nested[canonical] {
		t.Errorf("from the nested project: %v", nested)
	}
	if top := requirementDigests(root, "lean4", "models", links)["d"]; top[canonical] != nested[canonical] || top[short] != "" {
		t.Errorf("from models: %v", top)
	}
	// A project that is a link out of the repository carries nothing here.
	outside := t.TempDir()
	leanLinks(t, outside, "Links.lean", canonical)
	if err := os.Symlink(outside, filepath.Join(root, "linked")); err != nil {
		t.Fatal(err)
	}
	if d := requirementDigests(root, "lean4", "linked", links)["d"]; d[canonical] != "" {
		t.Errorf("a carrier outside the repository: %v", d)
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:stale-evidence-shown-stale — an AC link is digested like a REQ link, a grandfathered AC heading included, and its nested heading's text counts
func TestReqTextACLinks(t *testing.T) {
	root, _ := reqTextRepo(t)
	acHolds := "https://specscore.org/github.com/acme/wallet/spec/features/wallet#ac:reserve-holds"
	acLegacy := "https://specscore.org/github.com/acme/wallet/spec/features/wallet#ac:legacy"
	leanLinks(t, root, "AC.lean", acHolds, acLegacy)
	before := recordFirstDigests(t, root, filepath.Join(root, "m.md"), acHolds, acLegacy)
	if before[acHolds] == "" || before[acLegacy] == "" || before[acHolds] == before[acLegacy] {
		t.Fatalf("AC digests: %v", before)
	}
	editSpec(t, root, "A nested heading belongs to the AC.", "Edited under the nested heading.")
	if after := recordFirstDigests(t, root, filepath.Join(root, "m.md"), acHolds, acLegacy); after[acHolds] == before[acHolds] || after[acLegacy] != before[acLegacy] {
		t.Fatalf("AC digests after an edit: %v -> %v", before, after)
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:stale-evidence-shown-stale — a link that did not resolve when recorded keeps statement approval at reconfirm through the persisted report
func TestReqTextUnresolvableEndToEnd(t *testing.T) {
	root, prior := reqTextRepo(t, "https://specscore.org/github.com/acme/wallet/spec/features/wallet#req:missing")
	model, _ := judgeReqText(t, root, prior)
	if model["status"] != FormalCurrent || model["statement_approval"] != ApprovalReconfirm {
		t.Fatalf("unresolvable link: %v", model)
	}
}

// An empty per-declaration map is unknown, never current (review minor 2).
func TestReqTextEmptyInnerMap(t *testing.T) {
	if _, missing := requirementTextStatus(map[string]map[string]string{"d": {}}, map[string]map[string]string{"d": {}}); !missing {
		t.Fatal("an empty per-declaration map counted as current")
	}
}
