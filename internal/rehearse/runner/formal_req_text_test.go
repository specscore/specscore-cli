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
)

const (
	reqReserve = "https://specscore.org/github.com/acme/wallet/spec/features/wallet#req:reserve"
	reqCashOut = "https://specscore.org/github.com/acme/wallet/spec/features/wallet#req:cash-out"
	walletSpec = "# Feature: wallet\n\n**Status:** Approved\n\n## Requirements\n\n" +
		"#### REQ: reserve\n\nReserving never overdraws the paid balance.\n\n" +
		"#### REQ: cash-out\n\nA cash-out forfeits the bonus.\n\n" +
		"#### REQ: unlinked\n\nNo proposition formalizes this.\n\n" +
		"## Acceptance Criteria\n"
)

// reqTextRepo builds a repository whose origin names github.com/acme/wallet,
// with a Lean project at its root and the wallet Feature the fixture's
// declarations formalize, and records a model check of it. It returns the
// root and the persisted form of that run's report.
func reqTextRepo(t *testing.T) (string, RunReport) {
	t.Helper()
	root := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", "git@github.com:acme/wallet.git"}} {
		if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	makeLeanProject(t, root, ".")
	writeFile(t, filepath.Join(root, "spec", "features", "wallet", "README.md"), walletSpec)
	writeFile(t, filepath.Join(root, "go", "a.go"), "package a\n")
	gitAt(t, root, "c1")
	check := mutateJSON(t, readFixture(t, fixturePass), func(m map[string]any) {
		for _, d := range m["declarations"].([]any) {
			d.(map[string]any)["formalizes"] = []any{reqReserve}
		}
		firstDecl(m)["formalizes"] = []any{reqReserve, reqCashOut}
	})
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
		!strings.Contains(jsonString(t, model["changes"]), ChangeRequirementText) || conf["status"] != FormalCurrent {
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
	model, _ := judgeReqText(t, root, old)
	if model["status"] != FormalCurrent || model["statement_approval"] != ApprovalReconfirm {
		t.Fatalf("older record: %v", model)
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
	digests := requirementDigests(root, map[string][]string{"d": {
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
	if !requirementTextChanged(map[string]map[string]string{"d": {"l": ""}}, map[string]map[string]string{"d": {"l": ""}}) {
		t.Fatal("an unknown recorded digest is never current")
	}
}
