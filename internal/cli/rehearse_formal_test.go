package cli

import (
	jsonv1 "encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/specscore/specscore-cli/internal/rehearse/runner"
)

// formalWalletRepo builds a committed git repository holding a minimal Lean
// project, a model scenario that hands Rehearse a provider output recorded
// from task 7's Lean checker (kernel-check result from a hand-written report,
// see internal/rehearse/runner/formal_test.go), a conformance scenario and an
// ordinary scenario. It returns the repository root.
func formalWalletRepo(t *testing.T) string {
	t.Helper()
	fixture, err := filepath.Abs(filepath.Join("..", "rehearse", "runner", "testdata", "formal", "lean-check-pass-kernel-report.json"))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	files := map[string]string{
		"lean-toolchain":     "leanprover/lean4:v4.36.0\n",
		"lake-manifest.json": `{"version":"1.1.0","packages":[]}`,
		"lakefile.toml":      "name = \"wallet\"\n",
		"Wallet/Model.lean":  "def unitCents : Nat := 100\n",
		// The propositions the recorded output links, and the formal block
		// that makes the root the scenarios' formal project.
		"Wallet/Links.lean": walletLinks(),
		"specscore.yaml":    "formal:\n  lean4:\n    projects:\n      - .\n",
		"go/credits/a.go":   "package credits\n",
		"tests/model.md":    "# Rehearse: model\n\n**Verifies:** wallet#ac:model-sound\n**Formal:** model\n**Evidence-Output:** check.json\n\n```bash\ncp '" + fixture + "' check.json\n```\n",
		"tests/conformance.md": "# Rehearse: conformance\n\n**Verifies:** wallet#ac:reservations\n**Formal:** conformance\n**Evidence-Output:** conformance.json\n\n```bash\n" +
			`printf '%s' '{"method":"differential","implementation":{"name":"go:credits","paths":["go/credits"]},"reference_model":{"provider":"lean4","project":".","toolchain":"4.36.0","declarations":["Wallet.Credits.reserve"]},"generator":"seeded random requests","seed":20261210,"cases":5039,"domain":"non-negative amounts","exclusions":["negative numbers"],"mismatches":0,"result":"pass"}' > conformance.json` +
			"\n```\n",
		"tests/plain.md": "# Rehearse: plain\n\n**Verifies:** wallet#ac:plain\n\n```bash\necho ok\n```\n",
		// The Feature the fixture's declarations formalize, at the place its
		// links name (examples/lean-wallet in github.com/specscore/specscore):
		// a nested project in a repository whose root has no specscore.yaml.
		"examples/lean-wallet/specscore.yaml":                        "project:\n  title: Lean wallet example\n",
		"examples/lean-wallet/spec/features/credit-wallet/README.md": walletRequirements(),
	}
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitInitWithCommit(t, root)
	runGit(t, root, "remote", "add", "origin", "git@github.com:specscore/specscore.git")
	// A person approved the recorded check, its requirement text included,
	// and committed the record.
	writeWalletApprovals(t, root, fixture)
	if out, _, err := runRehearseCmd(t, "requirement-digests", filepath.Join(root, "formal-approvals.json")); err != nil ||
		!strings.Contains(out, "review the change and commit it") {
		t.Fatalf("requirement-digests: %v\n%s", err, out)
	}
	runGit(t, root, "add", "-A")
	runGit(t, root, "commit", "-q", "-m", "wallet")
	return root
}

// writeWalletApprovals writes the approval record the recorded check names
// (formal-approvals.json in the project), as --write-approvals writes it:
// each declaration's fingerprint, model, statement and links.
func writeWalletApprovals(t *testing.T, root, fixture string) {
	t.Helper()
	data, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Declarations []struct {
			Declaration, Fingerprint, Model, Statement string
			Formalizes                                 []string
		}
	}
	if err := jsonv1.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	approved := map[string]any{}
	for _, d := range out.Declarations {
		approved[d.Declaration] = map[string]any{"fingerprint": d.Fingerprint, "model": d.Model, "statement": d.Statement, "formalizes": d.Formalizes}
	}
	rec, err := jsonv1.Marshal(map[string]any{"digest": "sha256-structural-1", "toolchain": "4.36.0", "approved": approved})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "formal-approvals.json"), rec, 0o644); err != nil {
		t.Fatal(err)
	}
}

// walletIDs are the credit-wallet REQs the recorded output formalizes.
var walletIDs = []string{"cash-out-forfeits-bonus", "cash-out-paid-only", "exact-deduction", "no-overdraft",
	"paid-first", "reject-insufficient", "release-restores", "sub-unit-remainder"}

// walletLinks is a Lean source whose propositions formalize each wallet REQ,
// as the recorded output's links name them. The directive is built by
// concatenation so code deps does not read this file's lines as citations.
func walletLinks() string {
	var b strings.Builder
	for i, id := range walletIDs {
		fmt.Fprintf(&b, "/-- P%d.\n-- %s https://specscore.org/github.com/specscore/specscore/examples/lean-wallet/spec/features/credit-wallet#req:%s\n-/\ntheorem p%d : True := trivial\n\n",
			i, "specscore:formalizes", id, i)
	}
	return b.String()
}

// walletRequirements is a credit-wallet Feature with every REQ the fixture
// formalizes.
func walletRequirements() string {
	var b strings.Builder
	b.WriteString("# Feature: credit-wallet\n\n**Status:** Approved\n\n## Requirements\n\n")
	for _, id := range walletIDs {
		b.WriteString("#### REQ: " + id + "\n\nThe wallet keeps " + id + ".\n\n")
	}
	b.WriteString("## Acceptance Criteria\n")
	return b.String()
}

func readRunReport(t *testing.T, path string) runner.RunReport {
	t.Helper()
	rep, ok := runner.ReadReport(path)
	if !ok {
		t.Fatalf("no report at %s", path)
	}
	return rep
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:excluded-reported-not-run — the wallet scenarios record model_proved and testing; with formal scenarios excluded they are reported not-run with their earlier evidence, current or stale
func TestRehearseRun_FormalWalletEvidenceAndExclusion(t *testing.T) {
	root := formalWalletRepo(t)
	t.Chdir(root)
	report := filepath.Join(t.TempDir(), "latest.json")

	out, _, err := runRehearseCmd(t, "run", "--report-out", report, "tests")
	if err != nil {
		t.Fatalf("full run: %v\n%s", err, out)
	}
	for _, want := range []string{
		"model evidence: model_proved, result pass, 10 linked declaration(s) — about the formal model, not the implementation",
		"conformance (differential): testing on 5039 input(s), seed 20261210, 0 mismatch(es), result pass — not a proof",
		"Total: 3 scenario(s) — 3 pass, 0 fail, 0 skipped, 0 no-steps\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	first := readRunReport(t, report)
	classes := map[string]string{}
	for _, s := range first.Scenarios {
		classes[filepath.Base(s.File)] = s.EvidenceClass + "/" + s.EvidenceAuthority
	}
	if classes["model.md"] != "model_proved/model_proved" || classes["conformance.md"] != "verification_evidence/deterministically_verified" {
		t.Fatalf("recorded classes: %v", classes)
	}

	// An implementation-only commit, then a run without the formal toolchain.
	if err := os.WriteFile(filepath.Join(root, "go", "credits", "a.go"), []byte("package credits // changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, root, "commit", "-qam", "implementation only")
	out, _, err = runRehearseCmd(t, "run", "--exclude-tag", "formal", "--report-out", report, "tests")
	if err != nil {
		t.Fatalf("excluded run: %v\n%s", err, out)
	}
	for _, want := range []string{
		"not-run   tests/conformance.md  [wallet#ac:reservations]",
		"    not run: excluded by --exclude-tag formal\n",
		"result pass): stale — changed: implementation_code\n",
		"last model evidence (commit ",
		"result pass): current\n",
		"Total: 3 scenario(s) — 1 pass, 0 fail, 0 skipped, 0 no-steps, 2 not run\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	second := readRunReport(t, report)
	staleness := map[string]string{}
	for _, s := range second.Scenarios {
		if s.Formal != "" && (s.Status != runner.StatusNotRun || s.EvidenceClass != "" || len(s.PriorEvidence) != 1) {
			t.Fatalf("excluded scenario in the report: %+v", s)
		}
		if s.Formal != "" {
			staleness[filepath.Base(s.File)] = s.PriorEvidence[0].Staleness.Status
		}
	}
	// The persisted report carries the judgement, not only the human output.
	if staleness["model.md"] != runner.FormalCurrent || staleness["conformance.md"] != runner.FormalStale {
		t.Fatalf("persisted staleness: %v", staleness)
	}

	// A second excluded run against the report the first one wrote still
	// shows the evidence, judged again.
	again, _, err := runRehearseCmd(t, "run", "--exclude-tag", "formal", "--report-out", report, "tests")
	if err != nil {
		t.Fatalf("second excluded run: %v\n%s", err, again)
	}
	if strings.Count(again, "last model evidence") != 1 || !strings.Contains(again, "stale — changed: implementation_code\n") ||
		!strings.Contains(again, "result pass): current\n") {
		t.Fatalf("second excluded run lost the evidence:\n%s", again)
	}

	// A formalized REQ's text changes: the proof stays current, its statement
	// approval needs re-confirmation.
	req := filepath.Join(root, "examples", "lean-wallet", "spec", "features", "credit-wallet", "README.md")
	if err := os.WriteFile(req, []byte(strings.Replace(walletRequirements(), "The wallet keeps paid-first.", "Bonus credits go first.", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, root, "commit", "-qam", "requirement text")
	reqRun, _, err := runRehearseCmd(t, "run", "--exclude-tag", "formal", "--report-out", report, "tests")
	if err != nil || !strings.Contains(reqRun, "result pass): current — changed: requirement_text — statement approval: re-confirm\n") {
		t.Fatalf("requirement text change: %v\n%s", err, reqRun)
	}

	// Sol's sequence (#266): the model check runs again and passes, yet the
	// next excluded run still asks for re-confirmation: the baseline is the
	// committed approval record, which a rerun does not replace.
	// The live run itself says so: model_proved and re-confirm together.
	if out, _, err := runRehearseCmd(t, "run", "--report-out", report, "tests"); err != nil ||
		!strings.Contains(out, "model evidence: model_proved, result pass, 10 linked declaration(s) — about the formal model, not the implementation — changed: requirement_text — statement approval: re-confirm\n") {
		t.Fatalf("rerun: %v\n%s", err, out)
	}
	if out, _, err := runRehearseCmd(t, "run", "--exclude-tag", "formal", "--report-out", report, "tests"); err != nil ||
		!strings.Contains(out, "result pass): current — changed: requirement_text — statement approval: re-confirm\n") {
		t.Fatalf("after a successful rerun: %v\n%s", err, out)
	}
	// A person records the new text, reviews and commits it: current again.
	if _, _, err := runRehearseCmd(t, "requirement-digests", "formal-approvals.json"); err != nil {
		t.Fatal(err)
	}
	runGit(t, root, "commit", "-qam", "re-approve paid-first")
	if out, _, err := runRehearseCmd(t, "run", "--exclude-tag", "formal", "--report-out", report, "tests"); err != nil ||
		!strings.Contains(out, "model_proved, result pass): current\n") || strings.Contains(out, "re-confirm") {
		t.Fatalf("after re-approval: %v\n%s", err, out)
	}

	// With a filter, the excluded match is labelled and still not run; JSON
	// carries the not-run status.
	out, _, err = runRehearseCmd(t, "run", "--format", "json", "--filter", "wallet#ac:model-sound", "--exclude", "tests/model.md", "tests")
	if err != nil {
		t.Fatalf("filtered run: %v\n%s", err, out)
	}
	var reports []runner.ScenarioReport
	if err := jsonv1.Unmarshal([]byte(out), &reports); err != nil {
		t.Fatalf("json: %v\n%s", err, out)
	}
	notRun := 0
	for _, r := range reports {
		if r.Status == runner.StatusNotRun {
			notRun++
			if r.FilterStatus != "match" || r.Detail != "not run: excluded by --exclude tests/model.md" {
				t.Fatalf("filtered not-run: %+v", r)
			}
		}
	}
	if notRun != 1 {
		t.Fatalf("one not-run scenario expected, got %d", notRun)
	}

	out, _, err = runRehearseCmd(t, "run", "--filter", "wallet#ac:model-sound", "--exclude-tag", "formal", "tests")
	if err != nil || !strings.Contains(out, "[filter-match] not-run") || !strings.Contains(out, ", 1 not run\n") {
		t.Fatalf("filtered human run: %v\n%s", err, out)
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:model-evidence-sets-no-implementation-status — a run of model scenarios only records no run-level evidence class or authority
func TestRehearseRun_ModelOnlyRunHasNoRunEvidence(t *testing.T) {
	root := formalWalletRepo(t)
	t.Chdir(root)
	report := filepath.Join(t.TempDir(), "latest.json")
	if out, _, err := runRehearseCmd(t, "run", "--report-out", report, "tests/model.md"); err != nil {
		t.Fatalf("model-only run: %v\n%s", err, out)
	}
	rep := readRunReport(t, report)
	if len(rep.Scenarios) != 1 || rep.Scenarios[0].EvidenceClass != "model_proved" {
		t.Fatalf("model scenario: %+v", rep.Scenarios)
	}
	if rep.EvidenceClass != "" || rep.EvidenceAuthority != "" {
		t.Fatalf("run-level evidence from a model-only run: %q/%q", rep.EvidenceClass, rep.EvidenceAuthority)
	}
}

func TestRehearseRun_ExcludeRefusedWithCompare(t *testing.T) {
	_, _, err := runRehearseCmd(t, "run", "--compare", "a..b", "--exclude-tag", "formal")
	if err == nil || rehearseExit(t, err) != 2 || !strings.Contains(err.Error(), "do not apply to --compare") {
		t.Fatalf("--compare with --exclude-tag: %v", err)
	}
}
