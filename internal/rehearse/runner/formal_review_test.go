package runner

// Regression tests for the review of 20e401c6 (findings 1-11). Each test
// reproduces one finding.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/specscore/specscore-cli/internal/rehearse/blocks"
	"github.com/specscore/specscore-cli/pkg/cci"
)

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:model-proved-derived-not-supplied — null or empty fingerprints and model digests never count as approved (finding 1)
func TestReviewEmptyFingerprintsNeverApproved(t *testing.T) {
	noGit(t)
	root := t.TempDir()
	makeLeanProject(t, root, ".")
	pass := readFixture(t, fixturePass)
	for name, edit := range map[string]func(m map[string]any){
		"null": func(m map[string]any) {
			d := firstDecl(m)
			d["fingerprint"], d["model"], d["approved_fingerprint"], d["approved_model"] = nil, nil, "", ""
		},
		"empty": func(m map[string]any) {
			d := firstDecl(m)
			d["fingerprint"], d["model"], d["approved_fingerprint"], d["approved_model"] = "", "", "", ""
		},
	} {
		rep, _ := runModel(t, mutateJSON(t, pass, edit), root, formalOpts(root, false), StatusPass)
		if rep.EvidenceClass == cci.EvidenceModelProved {
			t.Errorf("%s fingerprints: model_proved", name)
		}
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:model-proved-derived-not-supplied — a declaration whose own facts break the policy fails, whatever result the provider reports (finding 1)
func TestReviewDeclarationFactsCheckedAgainstPolicy(t *testing.T) {
	noGit(t)
	root := t.TempDir()
	makeLeanProject(t, root, ".")
	pass := readFixture(t, fixturePass)
	for name, edit := range map[string]func(m map[string]any){
		"violations":       func(m map[string]any) { firstDecl(m)["violations"] = []any{"uses-sorry"} },
		"placeholders":     func(m map[string]any) { firstDecl(m)["placeholders"] = true },
		"not a theorem":    func(m map[string]any) { firstDecl(m)["kind"] = "axiom" },
		"vacuous":          func(m map[string]any) { firstDecl(m)["nonvacuous"] = false },
		"disallowed axiom": func(m map[string]any) { firstDecl(m)["axioms"] = []any{"sorryAx"} },
	} {
		rep, status := runModel(t, mutateJSON(t, pass, edit), root, formalOpts(root, false), StatusPass)
		if status == StatusPass || rep.EvidenceClass == cci.EvidenceModelProved {
			t.Errorf("%s: status %s class %s", name, status, rep.EvidenceClass)
		}
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:model-proved-derived-not-supplied — a negative model scenario whose step fails is never model_proved (finding 2)
func TestReviewExpectFailNeverModelProved(t *testing.T) {
	root := t.TempDir()
	makeLeanProject(t, root, ".")
	gitAt(t, root, "c1")
	fixture, _ := filepath.Abs(filepath.Join("testdata", "formal", fixturePass))
	file := filepath.Join(root, "neg.md")
	writeFile(t, file, "# Rehearse: neg\n\n**Verifies:** w#ac:x\n**Formal:** model\n**Evidence-Output:** out.json\n**Expect:** fail\n\n"+
		"```bash\ncp '"+fixture+"' out.json\n```\n\n```bash\nexit 1\n```\n")
	r := runWithOptions(bashRegistry(), []string{file}, RunOptions{Dir: root, GitSHA: "c1", ProvenanceResolved: true})[0]
	if r.EvidenceClass == cci.EvidenceModelProved || r.EvidenceAuthority == cci.EvidenceModelProved {
		t.Fatalf("expected-fail scenario with a failed step: %s/%s", r.EvidenceClass, r.EvidenceAuthority)
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:stale-evidence-shown-stale — unknown inputs fail closed: no implementation paths on a dirty tree, missing toolchain pin or manifest digest, empty fingerprint maps, fingerprints that differ while sources match (finding 3)
func TestReviewStalenessFailsClosed(t *testing.T) {
	dirtyImpl := baseInputs()
	dirtyImpl.ImplementationDigest = implementationDigest(t.TempDir(), nil, "c1", true)
	if got := EvaluateFormalStaleness("conformance", dirtyImpl, dirtyImpl); got.Status != FormalStale {
		t.Errorf("conformance recorded on a dirty tree without paths: %+v", got)
	}
	noSHA := baseInputs()
	noSHA.ImplementationDigest = implementationDigest(t.TempDir(), nil, "", false)
	if got := EvaluateFormalStaleness("conformance", noSHA, noSHA); got.Status != FormalStale {
		t.Errorf("conformance recorded without a commit: %+v", got)
	}

	for name, edit := range map[string]func(in *FormalInputs){
		"toolchain pin": func(in *FormalInputs) { in.ToolchainPin = "" },
		"manifest":      func(in *FormalInputs) { in.DependencyManifestDigest = "" },
	} {
		rec := baseInputs()
		edit(&rec)
		if got := EvaluateFormalStaleness("model", rec, rec); got.Status != FormalStale {
			t.Errorf("unknown %s: %+v", name, got)
		}
	}

	rec, cur := baseInputs(), baseInputs()
	rec.Fingerprints, rec.ModelDigests = map[string]string{}, map[string]string{}
	cur.Fingerprints, cur.ModelDigests = map[string]string{}, map[string]string{}
	cur.SourceDigest = "sha256:new"
	if got := EvaluateFormalStaleness("conformance", rec, cur); got.Status != FormalStale {
		t.Errorf("source change with empty fingerprint maps: %+v", got)
	}

	rec, cur = baseInputs(), baseInputs()
	cur.ModelDigests = map[string]string{"d": "changed"}
	if got := EvaluateFormalStaleness("conformance", rec, cur); got.Status != FormalStale {
		t.Errorf("model digest changed while the source digest matches: %+v", got)
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:model-proved-derived-not-supplied — evidence_class or evidence_authority anywhere in the output, in any case, is rejected (finding 4)
func TestReviewSuppliedClassRejectedAnywhere(t *testing.T) {
	noGit(t)
	root := t.TempDir()
	makeLeanProject(t, root, ".")
	makeLeanProject(t, root, "formal")
	pass := readFixture(t, fixturePass)
	for name, edit := range map[string]func(m map[string]any){
		"policy":       func(m map[string]any) { m["policy"].(map[string]any)["evidence_class"] = "model_proved" },
		"kernel check": func(m map[string]any) { m["kernel_check"].(map[string]any)["evidence_class"] = "model_proved" },
		"case variant": func(m map[string]any) { m["Evidence_Class"] = "model_proved" },
		"authority":    func(m map[string]any) { m["evidence_authority"] = "model_proved" },
		"in a list":    func(m map[string]any) { firstDecl(m)["violations"] = []any{map[string]any{"EVIDENCE_AUTHORITY": "x"}} },
	} {
		rep, status := runModel(t, mutateJSON(t, pass, edit), root, formalOpts(root, false), StatusPass)
		if status != StatusInconclusive || rep.ModelEvidence != nil {
			t.Errorf("model output, %s: status %s", name, status)
		}
	}
	for name, edit := range map[string]func(m map[string]any){
		"reference model": func(m map[string]any) { m["reference_model"].(map[string]any)["evidence_class"] = "model_proved" },
		"authority":       func(m map[string]any) { m["Evidence_Authority"] = "deterministically_verified" },
	} {
		rep, status := runConformance(t, conformanceJSON(t, edit), root, formalOpts(root, false), StatusPass)
		if status != StatusInconclusive || rep.ConformanceEvidence != nil {
			t.Errorf("conformance output, %s: status %s", name, status)
		}
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:model-evidence-sets-no-implementation-status — a scenario carrying model evidence or a model_proved class never feeds the run-level class, whatever its formal field says (finding 5)
func TestReviewRunEvidenceSkipsAnyModelEvidence(t *testing.T) {
	for name, r := range map[string]ScenarioReport{
		"authority": {Status: StatusPass, EvidenceClass: EvidenceClassVerificationEvidence, EvidenceAuthority: cci.EvidenceModelProved},
		"class":     {Status: StatusPass, EvidenceClass: cci.EvidenceModelProved},
		"record":    {Status: StatusPass, EvidenceClass: EvidenceClassVerificationEvidence, ModelEvidence: &ModelEvidence{}},
	} {
		if class, authority := deriveRunEvidence([]ScenarioReport{r}, "c1", false); class != "" || authority != "" {
			t.Errorf("%s: run evidence %q/%q", name, class, authority)
		}
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:excluded-reported-not-run — prior evidence is found when the excluded scenario is named relative to the working directory, from a subdirectory or with ./ (finding 7)
func TestReviewPriorEvidenceMatchesRelativePaths(t *testing.T) {
	root := t.TempDir()
	makeLeanProject(t, root, "formal")
	gitAt(t, root, "c1")
	in, err := inspectFormalProject("lean4", root, "formal")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "spec", "model.md"), "# Rehearse: m\n")
	prior := RunReport{Scenarios: []ScenarioReport{{File: "spec/model.md", Formal: "model",
		ModelEvidence: &ModelEvidence{Commit: "c1", Result: "pass", Inputs: in}}}}
	for _, c := range []struct{ cwd, file string }{
		{root, "./spec/model.md"},
		{filepath.Join(root, "spec"), "model.md"},
	} {
		t.Chdir(c.cwd)
		got := []ScenarioReport{{File: c.file, Status: StatusNotRun}}
		AttachPriorEvidence(got, prior, c.cwd, nil)
		if len(got[0].PriorEvidence) != 1 {
			t.Errorf("cwd %s file %s: no prior evidence", c.cwd, c.file)
		}
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:stale-evidence-shown-stale — fingerprints from a model check of this run are used only when that check saw the same project state and produced them (finding 7)
func TestReviewFreshFingerprintsOnlyFromMatchingChecks(t *testing.T) {
	root := t.TempDir()
	makeLeanProject(t, root, "formal")
	gitAt(t, root, "c1")
	in, err := inspectFormalProject("lean4", root, "formal")
	if err != nil {
		t.Fatal(err)
	}
	in.Fingerprints, in.ModelDigests = map[string]string{"d": "1"}, map[string]string{"d": "2"}
	prior := RunReport{Scenarios: []ScenarioReport{{File: filepath.Join(root, "m.md"), Formal: "model",
		ModelEvidence: &ModelEvidence{Commit: "c1", Result: "pass", Inputs: in}}}}
	// The sources change; a model check of an older state reports the old
	// fingerprints. It must not make the record look current.
	writeFile(t, filepath.Join(root, "formal", "Wallet", "Model.lean"), "def unitCents : Nat := 50 + 50\n")
	ran := []ScenarioReport{{ModelEvidence: &ModelEvidence{Result: "pass", Inputs: in}}}
	got := []ScenarioReport{{File: filepath.Join(root, "m.md"), Status: StatusNotRun}}
	AttachPriorEvidence(got, prior, root, ran)
	if got[0].PriorEvidence[0].Staleness.Status != FormalStale {
		t.Fatalf("fingerprints from a check of another state: %+v", got[0].PriorEvidence[0].Staleness)
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:model-proved-derived-not-supplied — one unapproved declaration fails the check and proves no declaration, even when the provider reports pass (finding 8)
func TestReviewPartialApprovalFails(t *testing.T) {
	noGit(t)
	root := t.TempDir()
	makeLeanProject(t, root, ".")
	stale := mutateJSON(t, readFixture(t, fixturePass), func(m map[string]any) { firstDecl(m)["approved_fingerprint"] = "1" })
	rep, status := runModel(t, stale, root, formalOpts(root, false), StatusPass)
	if status == StatusPass {
		t.Errorf("partial approval: status %s", status)
	}
	for _, d := range rep.ModelEvidence.Declarations {
		if d.EvidenceClass == cci.EvidenceModelProved {
			t.Errorf("partial approval: %s is model_proved", d.Declaration)
		}
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:model-proved-derived-not-supplied — provider output with an empty or null project is rejected (finding 9)
func TestReviewEmptyProjectRejected(t *testing.T) {
	noGit(t)
	root := t.TempDir()
	makeLeanProject(t, root, ".")
	for name, v := range map[string]any{"empty": "", "null": nil} {
		_, status := runModel(t, mutateJSON(t, readFixture(t, fixturePass), func(m map[string]any) { m["project"] = v }), root, formalOpts(root, false), StatusPass)
		if status != StatusInconclusive {
			t.Errorf("%s project: status %s", name, status)
		}
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:model-evidence-sets-no-implementation-status — a formal scenario never takes a cached result, even when the store holds an entry under its digest (finding 10)
func TestReviewFormalScenariosBypassTheCache(t *testing.T) {
	t.Setenv("WB_CCI_DIR", "")
	t.Setenv("WB_CCI_LEDGER", "")
	root := t.TempDir()
	makeLeanProject(t, root, ".")
	gitAt(t, root, strings.Repeat("c", 40))
	swap(t, &NowFn, func() time.Time { return time.Unix(1700000100, 0) })
	// Every file gets the same action digest, as a pre-formal binary that
	// ignored **Formal:** would have computed for this file.
	fixed, err := BuildScenarioEnvelope(writeTemp(t, root, "plain.md", "**Verifies:** w#ac:x\n\n```bash\ntrue\n```\n"), bashRegistry(), strings.Repeat("c", 40), "v1", "", root)
	if err != nil {
		t.Fatal(err)
	}
	swap(t, &buildScenarioEnvelopeFn, func(string, blocks.Registry, string, string, string, string) (cci.ActionEnvelope, error) {
		return fixed, nil
	})
	cciDir := filepath.Join(t.TempDir(), "cci")
	cfg := CCIConfig{Enabled: true, Dir: cciDir, LedgerPath: filepath.Join(cciDir, "ledger.jsonl"), Principal: "agent:t", RunnerVersion: "v1"}
	if r, err := RunWithCCI(bashRegistry(), []string{filepath.Join(root, "plain.md")}, RunOptions{}, cfg); err != nil || r[0].Status != StatusPass {
		t.Fatalf("seeding the cache: %+v %v", r, err)
	}
	model := filepath.Join(root, "model.md")
	writeFormalScenario(t, model, "model", filepath.Join("testdata", "formal", fixtureUnapproved), "")
	r, err := RunWithCCI(bashRegistry(), []string{model}, RunOptions{}, cfg)
	if err != nil || r[0].CacheHit || r[0].EvidenceClass == cci.EvidenceDeterministicallyVerified {
		t.Fatalf("formal scenario took a cached result: %+v %v", r, err)
	}
}

func writeTemp(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}
