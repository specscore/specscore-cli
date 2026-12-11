package runner

import (
	jsonv1 "encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/specscore/specscore-cli/internal/rehearse/scenario"
	"github.com/specscore/specscore-cli/pkg/cci"
)

// Provider outputs recorded from task 7's specscore-lean-check (Lean
// 4.36.0) on the lean-wallet example:
//   - lean-check-pass-kernel-report.json: real audit of all ten linked
//     declarations; the kernel-check result came from a hand-written
//     --kernel-check-report (kernel_check.source "report"), because lake check
//     cannot start on macOS. It is not a real Lean kernel pass.
//   - lean-check-one-unapproved.json: the same, with the approval of
//     Wallet.Credits.cashOut_forfeits_bonus removed (exit 1, result fail).
//   - lean-check-macos-inconclusive.json: a real run on macOS (exit 2,
//     kernel-check-could-not-start).
const (
	fixturePass         = "lean-check-pass-kernel-report.json"
	fixtureUnapproved   = "lean-check-one-unapproved.json"
	fixtureInconclusive = "lean-check-macos-inconclusive.json"
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "formal", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// mutateJSON decodes data, applies edit and re-encodes it.
func mutateJSON(t *testing.T, data []byte, edit func(m map[string]any)) []byte {
	t.Helper()
	var m map[string]any
	if err := jsonv1.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	edit(m)
	out, err := jsonv1.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func firstDecl(m map[string]any) map[string]any {
	return m["declarations"].([]any)[0].(map[string]any)
}

// makeLeanProject writes a minimal Lean project at root/rel: pinned
// toolchain, manifest, lakefile, a model file, build output under .lake (not
// digested) and a symlink (not digested).
func makeLeanProject(t *testing.T, root, rel string) string {
	t.Helper()
	dir := filepath.Join(root, rel)
	writeFile(t, filepath.Join(dir, "lean-toolchain"), "leanprover/lean4:v4.36.0\n")
	writeFile(t, filepath.Join(dir, "lake-manifest.json"), `{"version":"1.1.0","packages":[]}`)
	writeFile(t, filepath.Join(dir, "lakefile.toml"), "name = \"wallet\"\n")
	writeFile(t, filepath.Join(dir, "Wallet", "Model.lean"), "def unitCents : Nat := 100\n")
	writeFile(t, filepath.Join(dir, "Wallet", "notes.txt"), "not a source\n")
	writeFile(t, filepath.Join(dir, ".lake", "build", "Gen.lean"), "-- build output\n")
	if err := os.Symlink(filepath.Join(dir, "Wallet", "Model.lean"), filepath.Join(dir, "Link.lean")); err != nil {
		t.Fatal(err)
	}
	// The project holds the propositions the recorded outputs link, and the
	// root's formal: block lists it (review of #265, major 1).
	leanLinks(t, dir, "Links.lean", recordedLinks...)
	listFormalProject(t, root, rel)
	return dir
}

// recordedLinks are the links the recorded provider outputs' declarations
// formalize.
var recordedLinks = func() []string {
	var links []string
	for _, id := range []string{"cash-out-forfeits-bonus", "cash-out-paid-only", "exact-deduction", "no-overdraft",
		"paid-first", "reject-insufficient", "release-restores", "sub-unit-remainder"} {
		links = append(links, "https://specscore.org/github.com/specscore/specscore/examples/lean-wallet/spec/features/credit-wallet#req:"+id)
	}
	return links
}()

// listFormalProject adds rel to the lean4 projects of root's formal: block,
// writing the block (and the file) when there is none.
func listFormalProject(t *testing.T, root, rel string) {
	t.Helper()
	path := filepath.Join(root, "specscore.yaml")
	data, err := os.ReadFile(path)
	switch {
	case err != nil:
		writeFormalConfig(t, root, rel)
	case !strings.Contains(string(data), "\nformal:\n"):
		writeFile(t, path, string(data)+"formal:\n  lean4:\n    projects:\n      - "+rel+"\n")
	default:
		writeFile(t, path, string(data)+"      - "+rel+"\n")
	}
}

func formalOpts(root string, dirty bool) RunOptions {
	return RunOptions{Dir: root, GitSHA: "abc123", GitDirty: dirty, ProvenanceResolved: true}
}

// noGit makes every git call fail, so repoRootForDir and GitProvenance
// report nothing.
func noGit(t *testing.T) {
	swap(t, &ExecCommandFn, func(string, string, ...string) ([]byte, error) { return nil, errors.New("no git") })
}

// runModel records provider output data for a model scenario and derives its
// class as the runner's finish helper does.
func runModel(t *testing.T, data []byte, root string, opts RunOptions, stepStatus string) (ScenarioReport, string) {
	t.Helper()
	work := t.TempDir()
	writeFile(t, filepath.Join(work, "check.json"), string(data))
	sc := &scenario.Scenario{Formal: scenario.FormalModel, EvidenceOutput: "check.json"}
	var rep ScenarioReport
	status := applyFormalEvidence(&rep, sc, formalRun{file: filepath.Join(root, "s.md"), workDir: work, opts: opts}, stepStatus)
	rep.EvidenceClass = finishModelEvidence(&rep, status)
	return rep, status
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:model-proved-derived-not-supplied — a passing, fully approved check on a clean tree is model_proved; one unapproved declaration, a dirty tree, an unknown commit, a failed step or an inconclusive check is proposed_unapproved
func TestModelEvidenceDerivation(t *testing.T) {
	noGit(t)
	root := t.TempDir()
	makeLeanProject(t, root, ".")

	rep, status := runModel(t, readFixture(t, fixturePass), root, formalOpts(root, false), StatusPass)
	if status != StatusPass || rep.EvidenceClass != cci.EvidenceModelProved {
		t.Fatalf("pass fixture: status %s class %s (detail %q)", status, rep.EvidenceClass, rep.Detail)
	}
	m := rep.ModelEvidence
	if m.About != AboutFormalModel || m.Result != formalResultPass || m.Commit != "abc123" || m.GitDirty ||
		len(m.Declarations) != 10 || !strings.HasPrefix(m.DependencyManifestDigest, "sha256:") ||
		m.Inputs.ToolchainPin != "leanprover/lean4:v4.36.0" || !strings.HasPrefix(m.Inputs.SourceDigest, "sha256:") ||
		len(m.Inputs.Fingerprints) != 10 || len(m.Inputs.ModelDigests) != 10 || string(m.ProviderOutput) != string(readFixture(t, fixturePass)) {
		t.Fatalf("model record incomplete: %+v", m)
	}
	for _, d := range m.Declarations {
		if !d.Approved || d.EvidenceClass != cci.EvidenceModelProved || len(d.Formalizes) == 0 {
			t.Fatalf("declaration %+v", d)
		}
	}

	rep, status = runModel(t, readFixture(t, fixtureUnapproved), root, formalOpts(root, false), StatusFail)
	if status != StatusFail || rep.EvidenceClass != cci.EvidenceProposedUnapproved || !strings.Contains(rep.Detail, "not-approved") {
		t.Fatalf("unapproved: status %s class %s detail %q", status, rep.EvidenceClass, rep.Detail)
	}
	for _, d := range rep.ModelEvidence.Declarations {
		if d.EvidenceClass != cci.EvidenceProposedUnapproved {
			t.Fatalf("a failed check proves no declaration: %+v", d)
		}
		if d.Approved == (d.Declaration == "Wallet.Credits.cashOut_forfeits_bonus") {
			t.Fatalf("approval of %s = %v", d.Declaration, d.Approved)
		}
	}

	rep, _ = runModel(t, readFixture(t, fixturePass), root, formalOpts(root, true), StatusPass)
	if rep.EvidenceClass != cci.EvidenceProposedUnapproved || !rep.ModelEvidence.GitDirty {
		t.Fatalf("dirty tree: class %s", rep.EvidenceClass)
	}
	noCommit := formalOpts(root, false)
	noCommit.GitSHA = ""
	if rep, _ = runModel(t, readFixture(t, fixturePass), root, noCommit, StatusPass); rep.EvidenceClass != cci.EvidenceProposedUnapproved {
		t.Fatalf("unknown commit: class %s", rep.EvidenceClass)
	}
	if rep, status = runModel(t, readFixture(t, fixturePass), root, formalOpts(root, false), StatusFail); status != StatusFail || rep.EvidenceClass != cci.EvidenceProposedUnapproved {
		t.Fatalf("failed step: status %s class %s", status, rep.EvidenceClass)
	}
	rep, status = runModel(t, readFixture(t, fixtureInconclusive), root, formalOpts(root, false), StatusFail)
	if status != StatusInconclusive || rep.EvidenceClass != cci.EvidenceProposedUnapproved ||
		!strings.Contains(rep.Detail, "kernel-check-could-not-start") {
		t.Fatalf("inconclusive check: status %s class %s detail %q", status, rep.EvidenceClass, rep.Detail)
	}

	// A check with no linked declarations proves nothing.
	none := mutateJSON(t, readFixture(t, fixturePass), func(m map[string]any) { m["declarations"] = []any{} })
	if rep, _ = runModel(t, none, root, formalOpts(root, false), StatusPass); rep.EvidenceClass != cci.EvidenceProposedUnapproved {
		t.Fatalf("no declarations: class %s", rep.EvidenceClass)
	}
	// An approval recorded for an older statement does not count.
	stale := mutateJSON(t, readFixture(t, fixturePass), func(m map[string]any) { firstDecl(m)["approved_fingerprint"] = "1" })
	if rep, _ = runModel(t, stale, root, formalOpts(root, false), StatusPass); rep.EvidenceClass != cci.EvidenceProposedUnapproved {
		t.Fatalf("stale approval: class %s", rep.EvidenceClass)
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:model-proved-derived-not-supplied — provider output that supplies evidence_class, at the top level or in a declaration, or that is malformed, is rejected and nothing is recorded
func TestModelEvidenceRejectsProviderOutput(t *testing.T) {
	noGit(t)
	root := t.TempDir()
	makeLeanProject(t, root, ".")
	pass := readFixture(t, fixturePass)
	cases := map[string][]byte{
		"top-level class":   mutateJSON(t, pass, func(m map[string]any) { m["evidence_class"] = "model_proved" }),
		"declaration class": mutateJSON(t, pass, func(m map[string]any) { firstDecl(m)["evidence_class"] = "model_proved" }),
		"not json":          []byte("not json"),
		"missing key":       mutateJSON(t, pass, func(m map[string]any) { delete(m, "policy") }),
		"declarations type": mutateJSON(t, pass, func(m map[string]any) { m["declarations"] = "x" }),
		"declaration key":   mutateJSON(t, pass, func(m map[string]any) { delete(firstDecl(m), "fingerprint") }),
		"wrong type":        mutateJSON(t, pass, func(m map[string]any) { m["result"] = 5 }),
		"provider":          mutateJSON(t, pass, func(m map[string]any) { m["provider"] = "coq" }),
		"toolchain":         mutateJSON(t, pass, func(m map[string]any) { m["toolchain"] = " " }),
		"policy id":         mutateJSON(t, pass, func(m map[string]any) { m["policy"] = map[string]any{"id": ""} }),
		"result":            mutateJSON(t, pass, func(m map[string]any) { m["result"] = "proved" }),
		"declaration name":  mutateJSON(t, pass, func(m map[string]any) { firstDecl(m)["formalizes"] = []any{} }),
		"declaration result": mutateJSON(t, pass, func(m map[string]any) {
			firstDecl(m)["result"] = "proved"
		}),
	}
	for name, data := range cases {
		rep, status := runModel(t, data, root, formalOpts(root, false), StatusPass)
		if status != StatusInconclusive || rep.ModelEvidence != nil || rep.EvidenceClass != cci.EvidenceProposedUnapproved ||
			!strings.HasPrefix(rep.Detail, "inconclusive: provider output rejected: ") {
			t.Errorf("%s: status %s class %s record %v detail %q", name, status, rep.EvidenceClass, rep.ModelEvidence != nil, rep.Detail)
		}
	}
}

func TestModelEvidenceProjectAndOutputProblems(t *testing.T) {
	noGit(t)
	root := t.TempDir()
	pass := readFixture(t, fixturePass)

	// The provider's project has no pinned toolchain: inconclusive.
	rep, status := runModel(t, pass, root, formalOpts(root, false), StatusPass)
	if status != StatusInconclusive || rep.ModelEvidence.Result != formalResultInconclusive ||
		!strings.Contains(rep.Detail, "formal project: project \".\" has no lean-toolchain") {
		t.Fatalf("missing project: status %s detail %q", status, rep.Detail)
	}

	// A provider failure with violations is a fail.
	makeLeanProject(t, root, ".")
	failing := mutateJSON(t, pass, func(m map[string]any) { m["violations"] = []any{"axiom sorryAx"} })
	if rep, status = runModel(t, failing, root, formalOpts(root, false), StatusPass); status != StatusFail ||
		!strings.Contains(rep.Detail, "provider check failed: axiom sorryAx") {
		t.Fatalf("violations: status %s detail %q", status, rep.Detail)
	}

	// No output after passing steps is inconclusive; after a failing step the
	// step's status stands.
	sc := &scenario.Scenario{Formal: scenario.FormalModel, EvidenceOutput: "absent.json"}
	fr := formalRun{file: filepath.Join(root, "s.md"), workDir: t.TempDir(), opts: formalOpts(root, false)}
	rep = ScenarioReport{}
	if st := applyFormalEvidence(&rep, sc, fr, StatusPass); st != StatusInconclusive || !strings.Contains(rep.Detail, "wrote no evidence output at absent.json") {
		t.Fatalf("missing output: %s %q", st, rep.Detail)
	}
	if st := applyFormalEvidence(&ScenarioReport{}, sc, fr, StatusFail); st != StatusFail {
		t.Fatalf("missing output after a failed step: %s", st)
	}
	if class := finishModelEvidence(&ScenarioReport{}, StatusPass); class != cci.EvidenceProposedUnapproved {
		t.Fatalf("no record: %s", class)
	}
}

func TestFormalProvenance(t *testing.T) {
	calls := 0
	swap(t, &ExecCommandFn, func(dir, name string, args ...string) ([]byte, error) {
		calls++
		switch strings.Join(args, " ") {
		case "rev-parse HEAD":
			return []byte("feed\n"), nil
		case "status --porcelain":
			return []byte(""), nil
		case "rev-parse --show-toplevel":
			return []byte("/repo\n"), nil
		}
		return nil, errors.New("unexpected")
	})
	sha, dirty, root := formalRun{file: "/repo/a/s.md"}.provenance()
	if sha != "feed" || dirty || root != "/repo" || calls == 0 {
		t.Fatalf("lazy provenance: %q %v %q", sha, dirty, root)
	}

	noGit(t)
	if _, _, root = (formalRun{file: "/x/s.md", opts: RunOptions{Dir: "/opts"}}).provenance(); root != "/opts" {
		t.Fatalf("root from options: %q", root)
	}
	sha, _, root = formalRun{file: "/x/s.md", opts: RunOptions{GitSHA: "s", ProvenanceResolved: true}}.provenance()
	if sha != "s" || root != "/x" {
		t.Fatalf("resolved provenance: %q %q", sha, root)
	}
}

func TestProviderOutcomeHelpers(t *testing.T) {
	approval, yes, no, zero := "1", true, false, int64(0)
	o := providerOutput{Provider: "lean4", Result: formalResultPass,
		Policy:      providerPolicy{AllowedAxioms: []string{"propext"}, RequireTheorem: &yes, RequireNonvacuityWitness: &yes},
		KernelCheck: &providerKernelCheck{Result: formalResultPass, ExitCode: &zero},
		Declarations: []providerDeclaration{{Declaration: "d", Result: formalResultPass, Kind: "theorem", Axioms: []string{"propext"},
			Placeholders: &no, Fingerprint: "1", Model: "1", ApprovedFingerprint: &approval, ApprovedModel: &approval}}}
	if o.outcome() != formalResultPass || o.reasons() != "result pass" {
		t.Fatalf("clean: %s %q", o.outcome(), o.reasons())
	}
	o.Inconclusive = []string{"kernel"}
	if o.outcome() != formalResultInconclusive {
		t.Fatal("inconclusive reason")
	}
	o.Declarations[0].Result = formalResultFail
	o.Declarations[0].Violations = []string{"not-approved"}
	if o.outcome() != formalResultFail || o.reasons() != "kernel; d: not-approved" {
		t.Fatalf("worst result: %s %q", o.outcome(), o.reasons())
	}
	if worseResult(formalResultFail, formalResultPass) != formalResultFail {
		t.Fatal("fail outranks pass")
	}
	for _, c := range []struct{ step, result, want string }{
		{StatusInconclusive, formalResultPass, StatusInconclusive},
		{StatusFail, formalResultInconclusive, StatusInconclusive},
		{StatusFail, formalResultPass, StatusFail},
		{StatusPass, formalResultFail, StatusFail},
		{StatusPass, formalResultPass, StatusPass},
	} {
		if got := combineFormalStatus(c.step, c.result); got != c.want {
			t.Errorf("combine(%s, %s) = %s, want %s", c.step, c.result, got, c.want)
		}
	}
	fp, model := "1", "2"
	other := "3"
	for _, c := range []struct {
		d    providerDeclaration
		want bool
	}{
		{providerDeclaration{Fingerprint: "1", Model: "2", ApprovedFingerprint: &fp, ApprovedModel: &model}, true},
		{providerDeclaration{Fingerprint: "1", Model: "2", ApprovedFingerprint: &fp}, false},
		{providerDeclaration{Fingerprint: "1", Model: "2", ApprovedFingerprint: &fp, ApprovedModel: &other}, false},
		{providerDeclaration{Fingerprint: "1", Model: "2", ApprovedFingerprint: &fp, ApprovedModel: &model, Violations: []string{"not-approved"}}, false},
	} {
		if got := c.d.approved(); got != c.want {
			t.Errorf("approved(%+v) = %v", c.d, got)
		}
	}
	if firstNonEmpty("", "b") != "b" || firstNonEmpty("a", "b") != "a" || len(nonNilStrings(nil)) != 0 || nonNilStrings(nil) == nil {
		t.Fatal("small helpers")
	}
}

// conformanceJSON is a valid conformance result; edit adjusts it.
func conformanceJSON(t *testing.T, edit func(m map[string]any)) []byte {
	t.Helper()
	m := map[string]any{
		"method":         "differential",
		"implementation": map[string]any{"name": "go:credits", "paths": []any{"go/credits"}},
		"reference_model": map[string]any{
			"provider": "lean4", "project": "formal", "toolchain": "4.36.0",
			"declarations": []any{"Wallet.Credits.reserve"},
		},
		"generator":  "edge cases plus seeded random requests",
		"seed":       uint64(18446744073709551615),
		"cases":      5039,
		"domain":     "non-negative balances",
		"exclusions": []any{"negative numbers"},
		"mismatches": 0,
		"result":     "pass",
	}
	if edit != nil {
		edit(m)
	}
	out, err := jsonv1.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func runConformance(t *testing.T, data []byte, root string, opts RunOptions, stepStatus string) (ScenarioReport, string) {
	t.Helper()
	work := t.TempDir()
	writeFile(t, filepath.Join(work, "out", "conformance.json"), string(data))
	sc := &scenario.Scenario{Formal: scenario.FormalConformance, EvidenceOutput: filepath.Join("out", "conformance.json")}
	var rep ScenarioReport
	status := applyFormalEvidence(&rep, sc, formalRun{file: filepath.Join(root, "s.md"), workDir: work, opts: opts}, stepStatus)
	return rep, status
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:conformance-recorded-as-testing — a conformance result is recorded as testing with method, seed, case count, domain, exclusions and mismatches, and its scenario keeps an ordinary class
func TestConformanceEvidence(t *testing.T) {
	noGit(t)
	root := t.TempDir()
	makeLeanProject(t, root, "formal")
	writeFile(t, filepath.Join(root, "go", "credits", "credits.go"), "package credits\n")

	rep, status := runConformance(t, conformanceJSON(t, nil), root, formalOpts(root, false), StatusPass)
	c := rep.ConformanceEvidence
	if status != StatusPass || c == nil || c.About != AboutImplementation || c.PresentedAs != PresentedAsTesting ||
		c.Method != "differential" || c.Seed != "18446744073709551615" || c.Cases != 5039 || c.Domain != "non-negative balances" ||
		len(c.Exclusions) != 1 || c.Mismatches != 0 || c.Result != formalResultPass || c.Commit != "abc123" ||
		c.Implementation.Commit != "abc123" || c.ReferenceModel.Commit != "abc123" ||
		!strings.HasPrefix(c.Inputs.ImplementationDigest, "sha256:") || c.Inputs.SourceDigest == "" {
		t.Fatalf("conformance record: status %s %+v", status, c)
	}
	if rep.ModelEvidence != nil || rep.EvidenceClass != "" {
		t.Fatal("a conformance record carries no class of its own")
	}

	// A failing differential test fails the scenario and says what disagreed.
	failing := conformanceJSON(t, func(m map[string]any) {
		m["mismatches"], m["result"], m["seed"] = 2, "fail", "42"
		m["implementation"] = map[string]any{"name": "go:credits", "commit": "given"}
		m["reference_model"].(map[string]any)["commit"] = "model"
	})
	rep, status = runConformance(t, failing, root, formalOpts(root, false), StatusFail)
	if status != StatusFail || rep.Detail != "conformance test failed: 2 of 5039 cases disagree with the model (seed 42)" ||
		rep.ConformanceEvidence.Implementation.Commit != "given" || rep.ConformanceEvidence.ReferenceModel.Commit != "model" ||
		rep.ConformanceEvidence.Inputs.ImplementationDigest != "commit:abc123" {
		t.Fatalf("failing conformance: %s %q %+v", status, rep.Detail, rep.ConformanceEvidence)
	}

	// The reference model must exist in the repository.
	missing := conformanceJSON(t, func(m map[string]any) { m["reference_model"].(map[string]any)["project"] = "nowhere" })
	if rep, status = runConformance(t, missing, root, formalOpts(root, false), StatusPass); status != StatusInconclusive ||
		!strings.Contains(rep.Detail, "reference model: project \"nowhere\" has no lean-toolchain") {
		t.Fatalf("missing reference model: %s %q", status, rep.Detail)
	}
}

func TestConformanceEvidenceRejected(t *testing.T) {
	noGit(t)
	root := t.TempDir()
	cases := map[string]func(m map[string]any){
		"class":           func(m map[string]any) { m["evidence_class"] = "deterministically_verified" },
		"missing key":     func(m map[string]any) { delete(m, "exclusions") },
		"wrong type":      func(m map[string]any) { m["cases"] = "many" },
		"seed":            func(m map[string]any) { m["seed"] = 1.5 },
		"empty seed":      func(m map[string]any) { m["seed"] = "" },
		"method":          func(m map[string]any) { m["method"] = "fuzzing" },
		"implementation":  func(m map[string]any) { m["implementation"] = map[string]any{"name": " "} },
		"reference model": func(m map[string]any) { m["reference_model"].(map[string]any)["declarations"] = []any{} },
		"generator":       func(m map[string]any) { m["generator"] = "" },
		"escaping path": func(m map[string]any) {
			m["implementation"] = map[string]any{"name": "go:credits", "paths": []any{"../outside"}}
		},
		"null exclusions": func(m map[string]any) { m["exclusions"] = nil },
		"negative cases":  func(m map[string]any) { m["cases"] = -1 },
		"too many mismatches": func(m map[string]any) {
			m["mismatches"] = 6000
		},
		"result":              func(m map[string]any) { m["result"] = "inconclusive" },
		"pass with mismatch":  func(m map[string]any) { m["mismatches"] = 1 },
		"pass with no inputs": func(m map[string]any) { m["cases"] = 0 },
	}
	for name, edit := range cases {
		rep, status := runConformance(t, conformanceJSON(t, edit), root, formalOpts(root, false), StatusPass)
		if status != StatusInconclusive || rep.ConformanceEvidence != nil || !strings.HasPrefix(rep.Detail, "inconclusive: conformance output rejected: ") {
			t.Errorf("%s: status %s detail %q", name, status, rep.Detail)
		}
	}
	if rep, status := runConformance(t, []byte("[1]"), root, formalOpts(root, false), StatusPass); status != StatusInconclusive ||
		!strings.Contains(rep.Detail, "not a JSON object") {
		t.Fatalf("not an object: %s %q", status, rep.Detail)
	}
}

func TestSeedText(t *testing.T) {
	for raw, want := range map[string]string{`"abc"`: "abc", `-7`: "-7", `18446744073709551615`: "18446744073709551615"} {
		if got, err := seedText(jsonv1.RawMessage(raw)); err != nil || got != want {
			t.Errorf("seedText(%s) = %q, %v", raw, got, err)
		}
	}
	if _, err := seedText(jsonv1.RawMessage(`true`)); err == nil {
		t.Fatal("a boolean is not a seed")
	}
}

func TestInspectFormalProject(t *testing.T) {
	root := t.TempDir()
	makeLeanProject(t, root, "p")
	in, err := inspectFormalProject("lean4", root, "p")
	if err != nil || in.Provider != "lean4" || in.Project != "p" {
		t.Fatalf("inspect: %+v %v", in, err)
	}
	// Build output, non-source files and symlinks do not change the digest.
	writeFile(t, filepath.Join(root, "p", ".lake", "build", "More.lean"), "x")
	writeFile(t, filepath.Join(root, "p", "README.md"), "x")
	again, _ := inspectFormalProject("lean4", root, "p")
	if again.SourceDigest != in.SourceDigest {
		t.Fatal("digest covers only sources")
	}
	writeFile(t, filepath.Join(root, "p", "Wallet", "Proofs.lean"), "theorem t : True := trivial\n")
	if changed, _ := inspectFormalProject("lean4", root, "p"); changed.SourceDigest == in.SourceDigest {
		t.Fatal("a new proof changes the source digest")
	}

	for _, c := range []struct{ provider, project, want string }{
		{"coq", "p", "unsupported provider"},
		{"lean4", "/abs", "inside the repository"},
		{"lean4", "../up", "inside the repository"},
		{"lean4", "..", "inside the repository"},
	} {
		if _, err := inspectFormalProject(c.provider, root, c.project); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("inspect(%s, %s): %v", c.provider, c.project, err)
		}
	}
	writeFile(t, filepath.Join(root, "nomanifest", "lean-toolchain"), "v")
	if _, err := inspectFormalProject("lean4", root, "nomanifest"); err == nil || !strings.Contains(err.Error(), "lake-manifest.json") {
		t.Fatalf("missing manifest: %v", err)
	}

	swap(t, &walkDirFn, func(dir string, fn fs.WalkDirFunc) error { return fn(dir, nil, errors.New("walk")) })
	if _, err := inspectFormalProject("lean4", root, "p"); err == nil || !strings.Contains(err.Error(), "digesting") {
		t.Fatalf("walk error: %v", err)
	}
}

func TestDigestTreeReadError(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "a.lean"), "x")
	swap(t, &osReadFileFn, func(string) ([]byte, error) { return nil, errors.New("read") })
	if _, err := digestTree(root, func(string) bool { return true }); err == nil {
		t.Fatal("read error")
	}
}

func TestImplementationDigest(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go", "a.go"), "package a\n")
	if got := implementationDigest(root, nil, "abc", false); got != "commit:abc" {
		t.Fatal(got)
	}
	// Without paths, a dirty tree or an unknown commit leaves the
	// implementation unknown.
	if got := implementationDigest(root, nil, "abc", true); got != "" {
		t.Fatal(got)
	}
	if got := implementationDigest(root, nil, "", false); got != "" {
		t.Fatal(got)
	}
	d1 := implementationDigest(root, []string{"go", "missing"}, "abc", false)
	writeFile(t, filepath.Join(root, "go", "a.go"), "package a // changed\n")
	if d2 := implementationDigest(root, []string{"missing", "go"}, "def", false); d1 == d2 || !strings.HasPrefix(d2, "sha256:") {
		t.Fatal("implementation digest follows content, not commit")
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:no-formal-runs-as-before — a scenario that declares no **Formal:** runs as on origin/main: a prose **Evidence-Output:** label is not read (review of #265, minor)
func TestPlainScenarioIgnoresFormalLabels(t *testing.T) {
	file := filepath.Join(t.TempDir(), "plain.md")
	writeFile(t, file, "# Rehearse: plain\n\n**Verifies:** x#ac:y\n**Evidence-Output:** artifacts/test.json\n"+
		"**Formal-Project:** ../anywhere\n**Tags:** slow, Formal\n\n```bash\ntrue\n```\n")
	if r := Run(bashRegistry(), []string{file})[0]; r.Status != StatusPass || r.Formal != "" || len(r.Steps) != 1 {
		t.Fatalf("plain scenario: %+v", r)
	}
}
