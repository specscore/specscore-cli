package runner

// Regression tests for the second review (of 421cc376), findings 1-6.

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/specscore/specscore-cli/pkg/cci"
)

// assertNotProved runs each edit of the passing fixture and fails when one is
// still model_proved or passes.
func assertNotProved(t *testing.T, root string, edits map[string]func(m map[string]any)) {
	t.Helper()
	pass := readFixture(t, fixturePass)
	for name, edit := range edits {
		rep, status := runModel(t, mutateJSON(t, pass, edit), root, formalOpts(root, false), StatusPass)
		if status == StatusPass || rep.EvidenceClass == cci.EvidenceModelProved {
			t.Errorf("%s: status %s class %s", name, status, rep.EvidenceClass)
		}
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:model-proved-derived-not-supplied — model_proved needs a kernel check that is present and passed with exit code 0 and no reason (second review, finding 1)
func TestReview2KernelCheckRequired(t *testing.T) {
	noGit(t)
	root := t.TempDir()
	makeLeanProject(t, root, ".")
	kc := func(m map[string]any) map[string]any { return m["kernel_check"].(map[string]any) }
	assertNotProved(t, root, map[string]func(m map[string]any){
		"absent": func(m map[string]any) { delete(m, "kernel_check") },
		"null":   func(m map[string]any) { m["kernel_check"] = nil },
		"failed": func(m map[string]any) { kc(m)["result"], kc(m)["exit_code"] = "fail", 1 },
		"inconclusive": func(m map[string]any) {
			kc(m)["result"], kc(m)["reason"] = "inconclusive", "kernel-check-could-not-start"
		},
		"non-zero exit":  func(m map[string]any) { kc(m)["exit_code"] = 3 },
		"null exit code": func(m map[string]any) { kc(m)["exit_code"] = nil },
		"with a reason":  func(m map[string]any) { kc(m)["reason"] = "timed out" },
		"no result":      func(m map[string]any) { delete(kc(m), "result") },
	})
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:model-proved-derived-not-supplied — a weakened or incomplete policy, or a null fact, never loosens the check (second review, finding 2)
func TestReview2PolicyFailsClosed(t *testing.T) {
	noGit(t)
	root := t.TempDir()
	makeLeanProject(t, root, ".")
	pol := func(m map[string]any) map[string]any { return m["policy"].(map[string]any) }
	assertNotProved(t, root, map[string]func(m map[string]any){
		"theorem not required": func(m map[string]any) { pol(m)["require_theorem"] = false; firstDecl(m)["kind"] = "axiom" },
		"theorem key missing":  func(m map[string]any) { delete(pol(m), "require_theorem"); firstDecl(m)["kind"] = "axiom" },
		"witness not required": func(m map[string]any) {
			pol(m)["require_nonvacuity_witness"] = nil
			firstDecl(m)["nonvacuous"] = false
		},
		"sorryAx allowed": func(m map[string]any) {
			pol(m)["allowed_axioms"] = []any{"propext", "Classical.choice", "Quot.sound", "sorryAx"}
			firstDecl(m)["axioms"] = []any{"sorryAx"}
		},
		"compiler axiom allowed": func(m map[string]any) {
			pol(m)["allowed_axioms"] = []any{"propext", "Classical.choice", "Quot.sound", "Lean.ofReduceBool"}
			firstDecl(m)["axioms"] = []any{"Lean.ofReduceBool"}
		},
		"allowed axioms null": func(m map[string]any) { pol(m)["allowed_axioms"] = nil },
		"placeholders null":   func(m map[string]any) { firstDecl(m)["placeholders"] = nil },
		"axioms null":         func(m map[string]any) { firstDecl(m)["axioms"] = nil },
		"kind null":           func(m map[string]any) { firstDecl(m)["kind"] = nil },
	})
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:model-proved-derived-not-supplied — a reported policy weaker than the provider minimum fails the check, even where no declaration fact contradicts it (third review)
func TestReview3WeakerPolicyFails(t *testing.T) {
	noGit(t)
	root := t.TempDir()
	makeLeanProject(t, root, ".")
	pol := func(m map[string]any) map[string]any { return m["policy"].(map[string]any) }
	assertNotProved(t, root, map[string]func(m map[string]any){
		"witness not required, nonvacuous null": func(m map[string]any) {
			pol(m)["require_nonvacuity_witness"] = false
			for _, d := range m["declarations"].([]any) {
				d.(map[string]any)["nonvacuous"] = nil
			}
		},
		"theorem not required, every kind a theorem": func(m map[string]any) { pol(m)["require_theorem"] = false },
	})
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:stale-evidence-shown-stale — only a model_proved check supplies fresh fingerprints, and checks of one project merge (second review, finding 3)
func TestReview2FreshFingerprintsOnlyFromProvedChecks(t *testing.T) {
	root := t.TempDir()
	makeLeanProject(t, root, "formal")
	gitAt(t, root, "c1")
	old, err := inspectFormalProject("lean4", root, "formal")
	if err != nil {
		t.Fatal(err)
	}
	old.Fingerprints, old.ModelDigests = map[string]string{"d": "1"}, map[string]string{"d": "2"}
	old.ImplementationDigest = "commit:c1"
	prior := RunReport{Scenarios: []ScenarioReport{{File: filepath.Join(root, "c.md"), Formal: "conformance",
		ConformanceEvidence: &ConformanceEvidence{Commit: "c1", Result: "pass", Inputs: old}}}}
	// The model definitions change; a failing check of the new sources
	// reports the old fingerprints.
	writeFile(t, filepath.Join(root, "formal", "Wallet", "Model.lean"), "def unitCents : Nat := 50 + 50\n")
	cur, err := inspectFormalProject("lean4", root, "formal")
	if err != nil {
		t.Fatal(err)
	}
	cur.Fingerprints, cur.ModelDigests = old.Fingerprints, old.ModelDigests
	for name, m := range map[string]*ModelEvidence{
		"failed":       {Result: "fail", EvidenceClass: cci.EvidenceProposedUnapproved, Inputs: cur},
		"inconclusive": {Result: "inconclusive", EvidenceClass: cci.EvidenceProposedUnapproved, Inputs: cur},
		"unapproved":   {Result: "pass", EvidenceClass: cci.EvidenceProposedUnapproved, Inputs: cur},
	} {
		got := []ScenarioReport{{File: filepath.Join(root, "c.md"), Status: StatusNotRun}}
		AttachPriorEvidence(got, prior, root, []ScenarioReport{{ModelEvidence: m}})
		if got[0].PriorEvidence[0].Staleness.Status != FormalStale {
			t.Errorf("%s check supplied fingerprints: %+v", name, got[0].PriorEvidence[0].Staleness)
		}
		conf := &ConformanceEvidence{Inputs: cur}
		conf.Inputs.Fingerprints, conf.Inputs.ModelDigests = nil, nil
		LinkConformanceToModels([]ScenarioReport{{ModelEvidence: m}, {ConformanceEvidence: conf}})
		if conf.Inputs.Fingerprints != nil {
			t.Errorf("%s check linked to conformance: %v", name, conf.Inputs.Fingerprints)
		}
	}

	// Two proved checks of different declarations of one project merge.
	a, b := cur, cur
	a.Fingerprints, a.ModelDigests = map[string]string{"a": "1"}, map[string]string{"a": "2"}
	b.Fingerprints, b.ModelDigests = map[string]string{"b": "3"}, map[string]string{"b": "4"}
	conf := &ConformanceEvidence{Inputs: cur}
	conf.Inputs.Fingerprints, conf.Inputs.ModelDigests = nil, nil
	LinkConformanceToModels([]ScenarioReport{
		{ModelEvidence: &ModelEvidence{Result: "pass", EvidenceClass: cci.EvidenceModelProved, Inputs: a}},
		{ModelEvidence: &ModelEvidence{Result: "pass", EvidenceClass: cci.EvidenceModelProved, Inputs: b}},
		{ConformanceEvidence: conf},
	})
	if len(conf.Inputs.Fingerprints) != 2 || len(conf.Inputs.ModelDigests) != 2 {
		t.Fatalf("linked fingerprints not merged: %v %v", conf.Inputs.Fingerprints, conf.Inputs.ModelDigests)
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:stale-evidence-shown-stale — a model_proved check of the current state supplies fingerprints, so a proof-only change leaves conformance current
func TestReview2ProvedCheckSuppliesFingerprints(t *testing.T) {
	root := t.TempDir()
	makeLeanProject(t, root, "formal")
	gitAt(t, root, "c1")
	old, err := inspectFormalProject("lean4", root, "formal")
	if err != nil {
		t.Fatal(err)
	}
	old.Fingerprints, old.ModelDigests = map[string]string{"d": "1"}, map[string]string{"d": "2"}
	old.ImplementationDigest = "commit:c1"
	prior := RunReport{Scenarios: []ScenarioReport{{File: filepath.Join(root, "c.md"), Formal: "conformance",
		ConformanceEvidence: &ConformanceEvidence{Commit: "c1", Result: "pass", Inputs: old}}}}
	writeFile(t, filepath.Join(root, "formal", "Wallet", "Proofs.lean"), "-- a proof edit\n")
	cur, err := inspectFormalProject("lean4", root, "formal")
	if err != nil {
		t.Fatal(err)
	}
	cur.Fingerprints, cur.ModelDigests = old.Fingerprints, old.ModelDigests
	got := []ScenarioReport{{File: filepath.Join(root, "c.md"), Status: StatusNotRun}}
	AttachPriorEvidence(got, prior, root, []ScenarioReport{{ModelEvidence: &ModelEvidence{Result: "pass", EvidenceClass: cci.EvidenceModelProved, Inputs: cur}}})
	if st := got[0].PriorEvidence[0].Staleness; st.Status != FormalCurrent || len(st.Changes) != 1 || st.Changes[0] != ChangeProofBody {
		t.Fatalf("proof-only change with a proved check: %+v", st)
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:model-proved-derived-not-supplied — an empty toolchain pin makes the check inconclusive (second review, finding 5)
func TestReview2EmptyToolchainPinInconclusive(t *testing.T) {
	noGit(t)
	root := t.TempDir()
	makeLeanProject(t, root, ".")
	writeFile(t, filepath.Join(root, "lean-toolchain"), " \n")
	rep, status := runModel(t, readFixture(t, fixturePass), root, formalOpts(root, false), StatusPass)
	if status != StatusInconclusive || rep.EvidenceClass == cci.EvidenceModelProved {
		t.Fatalf("empty toolchain pin: status %s class %s", status, rep.EvidenceClass)
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:model-proved-derived-not-supplied — duplicate keys, blank formalizes links and null mismatches are rejected (second review, finding 6)
func TestReview2StrictOutputs(t *testing.T) {
	noGit(t)
	root := t.TempDir()
	makeLeanProject(t, root, ".")
	makeLeanProject(t, root, "formal")
	writeFile(t, filepath.Join(root, "go", "credits", "credits.go"), "package credits\n")
	if _, status := runConformance(t, conformanceJSON(t, nil), root, formalOpts(root, false), StatusPass); status != StatusPass {
		t.Fatalf("baseline conformance: %s", status)
	}
	pass := string(readFixture(t, fixturePass))
	// The first of two "policy" keys hides a supplied class from a decoder
	// that keeps the last.
	dup := strings.Replace(pass, "{", `{"policy": {"evidence_class": "model_proved"}, `, 1)
	if _, status := runModel(t, []byte(dup), root, formalOpts(root, false), StatusPass); status != StatusInconclusive {
		t.Errorf("duplicate key: status %s", status)
	}
	if _, status := runModel(t, []byte(`[1]`), root, formalOpts(root, false), StatusPass); status != StatusInconclusive {
		t.Errorf("not an object: status %s", status)
	}
	blank := mutateJSON(t, []byte(pass), func(m map[string]any) { firstDecl(m)["formalizes"] = []any{" "} })
	if _, status := runModel(t, blank, root, formalOpts(root, false), StatusPass); status != StatusInconclusive {
		t.Errorf("blank formalizes: status %s", status)
	}
	conf := conformanceJSON(t, func(m map[string]any) { m["mismatches"] = nil })
	if rep, status := runConformance(t, conf, root, formalOpts(root, false), StatusPass); status != StatusInconclusive || rep.ConformanceEvidence != nil {
		t.Errorf("null mismatches: status %s", status)
	}
	dupConf := strings.Replace(string(conformanceJSON(t, func(map[string]any) {})), "{", `{"reference_model": {"evidence_class": "model_proved"}, `, 1)
	if _, status := runConformance(t, []byte(dupConf), root, formalOpts(root, false), StatusPass); status != StatusInconclusive {
		t.Errorf("duplicate conformance key: status %s", status)
	}
}
