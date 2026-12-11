package runner

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/specscore/specscore-cli/internal/rehearse/scenario"
	"github.com/specscore/specscore-cli/pkg/cci"
)

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:stale-evidence-shown-stale — every cell of the invalidation table: each change makes exactly the dimensions the table marks stale and leaves the others current
func TestInvalidationTableEveryCell(t *testing.T) {
	// Rows of formal-specifications invalidation-rules, columns model proof,
	// statement approval, fidelity review, conformance.
	want := map[string][4]bool{
		ChangeProofBody:       {true, false, false, false},
		ChangeStatement:       {true, true, true, false},
		ChangeModel:           {true, true, true, true},
		ChangeRequirementText: {false, true, true, false},
		ChangeImplementation:  {false, false, false, true},
		ChangeToolchain:       {true, false, false, true},
	}
	for change, row := range want {
		stale := Invalidated([]string{change}, false)
		for i, dim := range dimensionOrder {
			got := false
			for _, s := range stale {
				got = got || s == dim
			}
			if got != row[i] {
				t.Errorf("%s × %s: stale = %v, want %v", change, dim, got, row[i])
			}
		}
	}
	// A toolchain change that changes a fingerprint also needs the statement
	// re-confirmed.
	if got := Invalidated([]string{ChangeToolchain}, true); !reflect.DeepEqual(got,
		[]string{DimensionModelProof, DimensionStatementApproval, DimensionConformance}) {
		t.Fatalf("toolchain with fingerprint change: %v", got)
	}
	if got := Invalidated(nil, false); got != nil {
		t.Fatalf("no change: %v", got)
	}
}

func baseInputs() FormalInputs {
	return FormalInputs{
		Provider: "lean4", Project: ".", SourceDigest: "sha256:src", ToolchainPin: "v4.36.0",
		DependencyManifestDigest: "sha256:deps",
		Fingerprints:             map[string]string{"d": "1"},
		ModelDigests:             map[string]string{"d": "2"},
		ImplementationDigest:     "sha256:impl",
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:stale-evidence-shown-stale — changes are detected input by input; an implementation-only change never makes a model record stale, and unknown fingerprints fail closed
func TestDetectChangesAndFormalStaleness(t *testing.T) {
	type c struct {
		name             string
		edit             func(cur *FormalInputs)
		changes          []string
		fp               bool
		model, conformed string
	}
	for _, tc := range []c{
		{"nothing", func(*FormalInputs) {}, nil, false, FormalCurrent, FormalCurrent},
		{"implementation only", func(cur *FormalInputs) { cur.ImplementationDigest = "sha256:other" },
			[]string{ChangeImplementation}, false, FormalCurrent, FormalStale},
		{"proof only", func(cur *FormalInputs) { cur.SourceDigest = "sha256:new" },
			[]string{ChangeProofBody}, false, FormalStale, FormalCurrent},
		{"statement", func(cur *FormalInputs) {
			cur.SourceDigest = "sha256:new"
			cur.Fingerprints = map[string]string{"d": "9"}
		}, []string{ChangeStatement}, true, FormalStale, FormalCurrent},
		{"model definitions", func(cur *FormalInputs) {
			cur.SourceDigest = "sha256:new"
			cur.ModelDigests = map[string]string{"d": "9"}
		}, []string{ChangeModel}, true, FormalStale, FormalStale},
		{"sources, fingerprints unknown", func(cur *FormalInputs) {
			cur.SourceDigest = "sha256:new"
			cur.Fingerprints, cur.ModelDigests = nil, nil
		}, []string{ChangeStatement, ChangeModel}, true, FormalStale, FormalStale},
		{"toolchain, same fingerprints", func(cur *FormalInputs) { cur.ToolchainPin = "v4.37.0" },
			[]string{ChangeToolchain}, false, FormalStale, FormalStale},
		{"dependency manifest", func(cur *FormalInputs) { cur.DependencyManifestDigest = "sha256:new" },
			[]string{ChangeToolchain}, false, FormalStale, FormalStale},
		{"toolchain, fingerprints unknown", func(cur *FormalInputs) {
			cur.ToolchainPin = "v4.37.0"
			cur.Fingerprints = nil
		}, []string{ChangeToolchain}, true, FormalStale, FormalStale},
	} {
		cur := baseInputs()
		tc.edit(&cur)
		changes, fp := DetectChanges(baseInputs(), cur)
		if !reflect.DeepEqual(changes, tc.changes) || fp != tc.fp {
			t.Errorf("%s: changes %v fp %v, want %v %v", tc.name, changes, fp, tc.changes, tc.fp)
		}
		if got := EvaluateFormalStaleness(scenario.FormalModel, baseInputs(), cur); got.Status != tc.model || got.Dimension != DimensionModelProof {
			t.Errorf("%s: model record %+v, want %s", tc.name, got, tc.model)
		}
		if got := EvaluateFormalStaleness(scenario.FormalConformance, baseInputs(), cur); got.Status != tc.conformed || got.Dimension != DimensionConformance {
			t.Errorf("%s: conformance record %+v, want %s", tc.name, got, tc.conformed)
		}
	}
	// A record without a source digest is never current.
	rec := baseInputs()
	rec.SourceDigest = ""
	if got := EvaluateFormalStaleness(scenario.FormalModel, rec, rec); got.Status != FormalStale {
		t.Fatalf("unknown recorded source: %+v", got)
	}
}

func TestReadReport(t *testing.T) {
	dir := t.TempDir()
	if _, ok := ReadReport(filepath.Join(dir, "missing.json")); ok {
		t.Fatal("missing report")
	}
	writeFile(t, filepath.Join(dir, "bad.json"), "{")
	if _, ok := ReadReport(filepath.Join(dir, "bad.json")); ok {
		t.Fatal("invalid report")
	}
	writeFile(t, filepath.Join(dir, "ok.json"), `{"scenarios":[{"file":"a.md","status":"pass"}]}`)
	if rep, ok := ReadReport(filepath.Join(dir, "ok.json")); !ok || len(rep.Scenarios) != 1 {
		t.Fatal("valid report")
	}
}

// gitAt stubs git so that root is the repository at commit sha.
func gitAt(t *testing.T, root, sha string) {
	swap(t, &ExecCommandFn, func(dir, name string, args ...string) ([]byte, error) {
		switch strings.Join(args, " ") {
		case "rev-parse --show-toplevel":
			return []byte(root + "\n"), nil
		case "rev-parse HEAD":
			return []byte(sha + "\n"), nil
		case "status --porcelain":
			return nil, nil
		}
		// The tree is clean, so a file at the commit is the file on disk.
		if len(args) == 2 && args[0] == "show" && strings.HasPrefix(args[1], sha+":") {
			return os.ReadFile(filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(args[1], sha+":"))))
		}
		return nil, errors.New("unexpected git call")
	})
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:excluded-reported-not-run — an excluded scenario carries the formal evidence the previous report recorded for it, shown stale once the model definitions or the implementation changed
func TestAttachPriorEvidence(t *testing.T) {
	root := t.TempDir()
	makeLeanProject(t, root, "formal")
	writeFile(t, filepath.Join(root, "go", "a.go"), "package a\n")
	gitAt(t, root, "c1")
	t.Chdir(root)

	inputs, err := inspectFormalProject("lean4", root, "formal")
	if err != nil {
		t.Fatal(err)
	}
	inputs.Fingerprints = map[string]string{"d": "1"}
	inputs.ModelDigests = map[string]string{"d": "2"}
	confInputs := inputs
	confInputs.ImplementationDigest = implementationDigest(root, []string{"go"}, "c1", false)
	// The model record keeps its declaration's links, which bind it again.
	inputs.RequirementDigests = requirementDigests(root, "lean4", "formal", map[string][]string{"d": recordedLinks})
	prior := RunReport{Scenarios: []ScenarioReport{
		{File: "spec/model.md", Formal: scenario.FormalModel, ModelEvidence: &ModelEvidence{Commit: "c1", Result: "pass", EvidenceClass: "model_proved", Inputs: inputs}},
		{File: "spec/conf.md", Formal: scenario.FormalConformance, EvidenceAuthority: "deterministically_verified",
			ConformanceEvidence: &ConformanceEvidence{Commit: "c1", Result: "pass", Implementation: ConformanceSubject{Paths: []string{"go"}}, Inputs: confInputs}},
		{File: "spec/plain.md", Status: StatusPass},
	}}
	excluded := func() []ScenarioReport {
		return []ScenarioReport{
			{File: "spec/model.md", Status: StatusNotRun},
			{File: filepath.Join(root, "spec", "conf.md"), Status: StatusNotRun},
			{File: "spec/plain.md", Status: StatusNotRun},
		}
	}
	// This run's model check of the same project supplies fresh fingerprints.
	ran := []ScenarioReport{{ModelEvidence: &ModelEvidence{EvidenceClass: "model_proved", Inputs: inputs}}, {Status: StatusPass}}

	got := excluded()
	AttachPriorEvidence(got, prior, root, ran)
	if len(got[0].PriorEvidence) != 1 || got[0].PriorEvidence[0].Staleness.Status != FormalCurrent ||
		got[0].PriorEvidence[0].EvidenceClass != "model_proved" || got[0].PriorEvidence[0].Commit != "c1" {
		t.Fatalf("unchanged model evidence: %+v", got[0].PriorEvidence)
	}
	if len(got[1].PriorEvidence) != 1 || got[1].PriorEvidence[0].Staleness.Status != FormalCurrent ||
		got[1].PriorEvidence[0].EvidenceClass != "deterministically_verified" {
		t.Fatalf("unchanged conformance evidence: %+v", got[1].PriorEvidence)
	}
	if got[2].PriorEvidence != nil {
		t.Fatal("an ordinary scenario has no formal evidence")
	}

	// The implementation changes: conformance stale, model proof current.
	writeFile(t, filepath.Join(root, "go", "a.go"), "package a // changed\n")
	got = excluded()
	AttachPriorEvidence(got, prior, root, ran)
	if got[0].PriorEvidence[0].Staleness.Status != FormalCurrent || got[1].PriorEvidence[0].Staleness.Status != FormalStale {
		t.Fatalf("implementation change: model %+v conformance %+v", got[0].PriorEvidence, got[1].PriorEvidence)
	}

	// A report written by an excluded run carries the evidence forward, so
	// the next excluded run judges it again.
	carried := RunReport{Scenarios: []ScenarioReport{
		{File: "spec/model.md", Status: StatusNotRun, PriorEvidence: got[0].PriorEvidence},
		{File: "spec/conf.md", Status: StatusNotRun, PriorEvidence: got[1].PriorEvidence},
	}}
	again := excluded()
	AttachPriorEvidence(again, carried, root, nil)
	if len(again[0].PriorEvidence) != 1 || again[0].PriorEvidence[0].Staleness.Status != FormalCurrent || again[0].PriorEvidence[0].Commit != "c1" ||
		len(again[1].PriorEvidence) != 1 || again[1].PriorEvidence[0].Staleness.Status != FormalStale ||
		!reflect.DeepEqual(again[1].PriorEvidence[0].ImplementationPaths, []string{"go"}) {
		t.Fatalf("carried-forward evidence: %+v / %+v", again[0].PriorEvidence, again[1].PriorEvidence)
	}

	// The model definitions change (no fresh check): both stale.
	writeFile(t, filepath.Join(root, "formal", "Wallet", "Model.lean"), "def unitCents : Nat := 50 + 50\n")
	got = excluded()
	AttachPriorEvidence(got, prior, root, nil)
	if got[0].PriorEvidence[0].Staleness.Status != FormalStale || got[1].PriorEvidence[0].Staleness.Status != FormalStale {
		t.Fatalf("model change: model %+v conformance %+v", got[0].PriorEvidence, got[1].PriorEvidence)
	}
}

func TestSamePriorFileAndRoots(t *testing.T) {
	// Paths that do not exist are compared cleaned.
	for _, c := range []struct {
		file, prior, cwd, root string
		want                   bool
	}{
		{"/repo/a/b.md", "a/b.md", "/repo", "", true},
		{"/repo/a/b.md", "a/b.md", "/repo/a", "/repo", true},
		{"/repo/a/b.md", "b.md", "/repo/a", "/repo", true},
		{"/repo/a/b.md", "/repo/a/./b.md", "/elsewhere", "", true},
		{"/repo/a/b.md", "a/c.md", "/repo", "/repo", false},
	} {
		if got := samePriorFile(c.file, c.prior, c.cwd, c.root); got != c.want {
			t.Errorf("samePriorFile(%+v) = %v", c, got)
		}
	}

	// Outside a repository the scenario's directory is the root.
	noGit(t)
	root := t.TempDir()
	makeLeanProject(t, root, "p")
	in, _ := inspectFormalProject("lean4", root, "p")
	in.RequirementDigests = requirementDigests(root, "lean4", "p", map[string][]string{"d": recordedLinks})
	prior := RunReport{Scenarios: []ScenarioReport{{File: filepath.Join(root, "m.md"), Formal: scenario.FormalModel,
		ModelEvidence: &ModelEvidence{Commit: "c1", Inputs: in}}}}
	got := []ScenarioReport{{File: filepath.Join(root, "m.md"), Status: StatusNotRun}}
	AttachPriorEvidence(got, prior, root, nil)
	if len(got[0].PriorEvidence) != 1 || got[0].PriorEvidence[0].Staleness.Status != FormalCurrent {
		t.Fatalf("without git, unchanged sources: %+v", got[0].PriorEvidence)
	}

	// Evidence recorded without a commit, or from a dirty tree, is never
	// current (review finding 3).
	prior.Scenarios[0].ModelEvidence.Commit = ""
	got = []ScenarioReport{{File: filepath.Join(root, "m.md"), Status: StatusNotRun}}
	AttachPriorEvidence(got, prior, root, nil)
	if st := got[0].PriorEvidence[0].Staleness; st.Status != FormalStale || st.Reason != "recorded_without_commit" {
		t.Fatalf("no commit: %+v", st)
	}
	prior.Scenarios[0].ModelEvidence.Commit, prior.Scenarios[0].ModelEvidence.GitDirty = "c1", true
	got = []ScenarioReport{{File: filepath.Join(root, "m.md"), Status: StatusNotRun}}
	AttachPriorEvidence(got, prior, root, nil)
	if st := got[0].PriorEvidence[0].Staleness; st.Status != FormalStale || st.Reason != "recorded_from_dirty_worktree" || !got[0].PriorEvidence[0].GitDirty {
		t.Fatalf("dirty: %+v", got[0].PriorEvidence[0])
	}
}

func TestLinkConformanceToModels(t *testing.T) {
	model := baseInputs()
	same := baseInputs()
	same.Fingerprints, same.ModelDigests = nil, nil
	other := same
	other.SourceDigest = "sha256:other"
	reports := []ScenarioReport{
		{ModelEvidence: &ModelEvidence{EvidenceClass: cci.EvidenceModelProved, Inputs: model}},
		{ConformanceEvidence: &ConformanceEvidence{Inputs: same}},
		{ConformanceEvidence: &ConformanceEvidence{Inputs: other}},
		{ConformanceEvidence: &ConformanceEvidence{Inputs: FormalInputs{Provider: "lean4", Project: "elsewhere"}}},
		{Status: StatusPass},
	}
	LinkConformanceToModels(reports)
	if !reflect.DeepEqual(reports[1].ConformanceEvidence.Inputs.Fingerprints, model.Fingerprints) ||
		!reflect.DeepEqual(reports[1].ConformanceEvidence.Inputs.ModelDigests, model.ModelDigests) {
		t.Fatal("same project, same sources: fingerprints linked")
	}
	if reports[2].ConformanceEvidence.Inputs.Fingerprints != nil || reports[3].ConformanceEvidence.Inputs.Fingerprints != nil {
		t.Fatal("different sources or project: not linked")
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:excluded-reported-not-run — exclusion by path, directory, glob and tag reports each excluded scenario not-run with the rule that excluded it
func TestExclusionPartition(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	writeFile(t, "a/model.md", "# Rehearse: m\n\n**Verifies:** x#ac:m\n**Formal:** model\n**Evidence-Output:** c.json\n")
	writeFile(t, "a/plain.md", "# Rehearse: p\n\n**Verifies:** x#ac:p\n")
	writeFile(t, "b/tagged.md", "# Rehearse: t\n\n**Verifies:** x#ac:t\n**Tags:** Slow\n")
	writeFile(t, "b/broken.md", "# Rehearse: b\n\n**Formal:** model\n")
	files := []string{"a/model.md", "a/plain.md", "b/tagged.md", "b/broken.md"}

	if (Exclusion{}).Active() {
		t.Fatal("empty exclusion")
	}
	run, excluded := Exclusion{}.Partition(files)
	if len(run) != 4 || excluded != nil {
		t.Fatal("nothing excluded")
	}

	run, excluded = Exclusion{Tags: []string{" FORMAL ", "slow"}}.Partition(files)
	if !reflect.DeepEqual(run, []string{"a/plain.md", "b/broken.md"}) || len(excluded) != 2 {
		t.Fatalf("by tag: run %v excluded %v", run, excluded)
	}
	if e := excluded[0]; e.Status != StatusNotRun || e.Formal != scenario.FormalModel || e.Detail != "not run: excluded by --exclude-tag formal" ||
		!reflect.DeepEqual(e.Verifies, []string{"x#ac:m"}) || e.Bag == nil || e.Steps == nil {
		t.Fatalf("not-run report: %+v", e)
	}

	run, excluded = Exclusion{Paths: []string{"b", "a/pl*.md"}}.Partition(files)
	if !reflect.DeepEqual(run, []string{"a/model.md"}) || len(excluded) != 3 {
		t.Fatalf("by path: run %v excluded %v", run, excluded)
	}
	if excluded[0].Detail != "not run: excluded by --exclude a/pl*.md" || excluded[1].Detail != "not run: excluded by --exclude b" ||
		len(excluded[2].Verifies) != 0 {
		t.Fatalf("path reasons: %+v", excluded)
	}
	if _, excluded = (Exclusion{Paths: []string{"a/model.md"}}).Partition(files); len(excluded) != 1 {
		t.Fatal("exact file")
	}
	if CountNotRun(append(excluded, ScenarioReport{Status: StatusPass})) != 1 {
		t.Fatal("count not-run")
	}

	swap(t, &absPathFn, func(string) (string, error) { return "", errors.New("no cwd") })
	if got := absPath("x/../y"); got != "y" {
		t.Fatalf("absPath fallback: %q", got)
	}
}

func TestFormalRendering(t *testing.T) {
	if got := TotalsSuffix(map[string]int{}); got != "" {
		t.Fatalf("no suffix: %q", got)
	}
	if got := TotalsSuffix(map[string]int{StatusInconclusive: 1, StatusNotRun: 2}); got != ", 1 inconclusive, 2 not run" {
		t.Fatal(got)
	}
	var buf bytes.Buffer
	reports := []ScenarioReport{
		{File: "m.md", Status: StatusPass, ModelEvidence: &ModelEvidence{EvidenceClass: "model_proved", Result: "pass", Declarations: make([]DeclarationEvidence, 2)}},
		{File: "c.md", Status: StatusPass, ConformanceEvidence: &ConformanceEvidence{Method: "differential", Cases: 9, Seed: "7", Result: "pass"}},
		{File: "x.md", Status: StatusNotRun, Detail: "not run: excluded by --exclude-tag formal", PriorEvidence: []PriorEvidence{
			{Formal: "model", Commit: "0123456789abcdef", Result: "pass", Staleness: FormalStaleness{Status: FormalStale, Changes: []string{ChangeModel},
				StatementApproval: ApprovalReconfirm}},
			{Formal: "conformance", Commit: "abc", Result: "pass", EvidenceClass: "deterministically_verified", GitDirty: true,
				Staleness: FormalStaleness{Status: FormalStale, Reason: "recorded_from_dirty_worktree"}},
			{Formal: "model", Result: "pass", Staleness: FormalStaleness{Status: FormalStale}},
		}},
	}
	RenderHuman(&buf, reports)
	out := buf.String()
	for _, want := range []string{
		"    model evidence: model_proved, result pass, 2 linked declaration(s) — about the formal model, not the implementation\n",
		"    conformance (differential): testing on 9 input(s), seed 7, 0 mismatch(es), result pass — not a proof\n",
		"not-run   x.md",
		"    not run: excluded by --exclude-tag formal\n",
		"    last model evidence (commit 0123456789ab, no class, result pass): stale — changed: model_definitions — statement approval: re-confirm\n",
		"    last conformance evidence (commit abc, dirty, deterministically_verified, result pass): stale — recorded_from_dirty_worktree\n",
		"    last model evidence (commit unknown, no class, result pass): stale\n",
		"Total: 3 scenario(s) — 2 pass, 0 fail, 0 skipped, 0 no-steps, 1 not run\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:model-proved-derived-not-supplied — no scenario may declare model_proved, and a formal scenario may not declare any class
func TestDeclaredModelProvedRejected(t *testing.T) {
	for _, c := range []struct{ class, authority string }{{"model_proved", ""}, {"", "model_proved"}} {
		if err := ValidateEvidenceAuthority("", c.class, c.authority, true); err == nil || !strings.Contains(err.Error(), "never declared") {
			t.Errorf("declared %+v: %v", c, err)
		}
	}
	sc := &scenario.Scenario{Formal: scenario.FormalConformance, EvidenceClass: EvidenceClassVerificationEvidence}
	if _, _, err := deriveScenarioEvidence(sc, StatusPass); err == nil || !strings.Contains(err.Error(), "formal scenario") {
		t.Fatalf("formal scenario with a declared class: %v", err)
	}
}

// writeFormalScenario writes a scenario whose bash step copies fixture into
// the working directory as the evidence output.
func writeFormalScenario(t *testing.T, path, kind, fixture, extra string) {
	t.Helper()
	abs, err := filepath.Abs(fixture)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, "# Rehearse: formal\n\n**Verifies:** wallet#ac:x\n**Formal:** "+kind+"\n**Evidence-Output:** out.json\n"+extra+
		"\n```bash\ncp '"+abs+"' out.json\n```\n")
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:model-evidence-sets-no-implementation-status — a model_proved scenario carries its class in both evidence fields, never deterministically_verified, and is left out of the run-level class
func TestRunFormalScenarios(t *testing.T) {
	root := t.TempDir()
	makeLeanProject(t, root, ".")
	gitAt(t, root, "c1")
	model := filepath.Join(root, "model.md")
	writeFormalScenario(t, model, "model", filepath.Join("testdata", "formal", fixturePass), "")
	expectFail := filepath.Join(root, "unapproved.md")
	writeFormalScenario(t, expectFail, "model", filepath.Join("testdata", "formal", fixtureUnapproved), "**Expect:** fail\n")
	declared := filepath.Join(root, "declared.md")
	writeFormalScenario(t, declared, "model", filepath.Join("testdata", "formal", fixturePass), "**Evidence-Class:** verification_evidence\n")
	noSteps := filepath.Join(root, "nosteps.md")
	writeFile(t, noSteps, "# Rehearse: n\n\n**Verifies:** wallet#ac:n\n**Formal:** model\n**Evidence-Output:** out.json\n")

	reports := runWithOptions(bashRegistry(), []string{model, expectFail, declared, noSteps}, RunOptions{Dir: root, GitSHA: "c1", ProvenanceResolved: true})
	if r := reports[0]; r.Status != StatusPass || r.EvidenceClass != "model_proved" || r.EvidenceAuthority != "model_proved" || r.Formal != "model" {
		t.Fatalf("model scenario: %s %s %s %q", r.Status, r.EvidenceClass, r.EvidenceAuthority, r.Detail)
	}
	if r := reports[1]; r.Status != StatusPass || r.EvidenceClass != "proposed_unapproved" || r.EvidenceAuthority != "proposed_unapproved" {
		t.Fatalf("expected-fail unapproved check: %s %s", r.Status, r.EvidenceClass)
	}
	if r := reports[2]; r.Status != StatusInconclusive || r.ModelEvidence != nil || r.Formal != "model" {
		t.Fatalf("declared class: %s %q", r.Status, r.Detail)
	}
	if r := reports[3]; r.Status != StatusNoSteps || r.EvidenceClass != "proposed_unapproved" {
		t.Fatalf("no steps: %s %s", r.Status, r.EvidenceClass)
	}
	for _, r := range reports {
		if r.EvidenceClass == "deterministically_verified" || r.EvidenceAuthority == "deterministically_verified" || r.EvidenceClass == EvidenceClassVerificationEvidence {
			t.Fatalf("model evidence must never carry an implementation class: %+v", r)
		}
	}
	class, authority := deriveRunEvidence(reports[:2], "c1", false)
	if class != "" || authority != "" {
		t.Fatalf("model scenarios contribute nothing to the run: %q %q", class, authority)
	}

	// The scenario's working directory is gone, and the record kept the output.
	if _, err := os.Stat(filepath.Join(root, "out.json")); err == nil {
		t.Fatal("the output belongs to the scenario's working directory")
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:model-evidence-sets-no-implementation-status — a clean model_proved run writes no reusable CCI cache entry, so the next run checks the model again
func TestRunWithCCI_ModelEvidenceNeverCached(t *testing.T) {
	t.Setenv("WB_CCI_DIR", "")
	t.Setenv("WB_CCI_LEDGER", "")
	root := t.TempDir()
	makeLeanProject(t, root, ".")
	gitAt(t, root, strings.Repeat("c", 40))
	scen := filepath.Join(root, "model.md")
	writeFormalScenario(t, scen, "model", filepath.Join("testdata", "formal", fixturePass), "")
	cciDir := filepath.Join(t.TempDir(), "cci")
	cfg := CCIConfig{Enabled: true, Dir: cciDir, LedgerPath: filepath.Join(cciDir, "ledger.jsonl"), Principal: "agent:t", RunnerVersion: "v1"}

	for i := range 2 {
		reports, err := RunWithCCI(bashRegistry(), []string{scen}, RunOptions{}, cfg)
		if err != nil || len(reports) != 1 || reports[0].CacheHit || reports[0].EvidenceClass != "model_proved" {
			t.Fatalf("run %d: %+v %v", i, reports, err)
		}
	}
	if _, err := os.Stat(filepath.Join(cciDir, "objects")); !os.IsNotExist(err) {
		t.Fatalf("model evidence must never be written to the CCI store: %v", err)
	}
}
