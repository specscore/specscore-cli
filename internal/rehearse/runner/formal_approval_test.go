package runner

// The requirement-text baseline is the committed approval record
// (specscore/specscore-cli#266, option 2), and a provider output that repeats
// a declaration is rejected (specscore/specscore-cli#267).

import (
	jsonv1 "encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/specscore/specscore-cli/pkg/cci"
)

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:model-proved-derived-not-supplied — a provider output that repeats a declaration is rejected as inconclusive, so a second row can never drop the first row's links from binding (#267)
func TestProviderOutputRepeatedDeclaration(t *testing.T) {
	noGit(t)
	root := t.TempDir()
	makeLeanProject(t, root, ".")
	repeated := mutateJSON(t, readFixture(t, fixturePass), func(m map[string]any) {
		decls := m["declarations"].([]any)
		again := map[string]any{}
		for k, v := range decls[0].(map[string]any) {
			again[k] = v
		}
		again["formalizes"] = []any{recordedLinks[0]}
		m["declarations"] = append(decls, again)
	})
	rep, status := runModel(t, repeated, root, formalOpts(root, false), StatusPass)
	if status != StatusInconclusive || rep.ModelEvidence != nil || rep.EvidenceClass != cci.EvidenceProposedUnapproved ||
		!strings.Contains(rep.Detail, "provider output rejected: ") || !strings.Contains(rep.Detail, "repeated") {
		t.Fatalf("repeated declaration: status %s class %s record %v detail %q", status, rep.EvidenceClass, rep.ModelEvidence != nil, rep.Detail)
	}
}

// rerunWallet runs the wallet check again in root, as a fresh model run
// writing the same --report-out does, and returns the new persisted report
// (with the prior conformance entry kept).
func rerunWallet(t *testing.T, root string, prior RunReport, opts RunOptions) RunReport {
	t.Helper()
	rep, status := runModel(t, walletCheck(t), root, opts, StatusPass)
	if status != StatusPass {
		t.Fatalf("rerun: %s %q", status, rep.Detail)
	}
	rep.File, rep.Formal = filepath.Join(root, "m.md"), "model"
	return roundTrip(t, RunReport{Scenarios: []ScenarioReport{rep, prior.Scenarios[1]}})
}

const (
	reserveText = "Reserving never overdraws the paid balance."
	reserveEdit = "Reserving may overdraw the bonus."
)

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:requirement-baseline-is-approval-record — Sol's sequence (review of #265, major 3): approve, change only the REQ text, rerun the check, then run with --exclude-tag formal; statement approval stays reconfirm
func TestReqTextBaselineSurvivesRerun(t *testing.T) {
	root, prior := reqTextRepo(t)
	editSpec(t, root, reserveText, reserveEdit)
	if model, _ := judgeReqText(t, root, prior); model["statement_approval"] != ApprovalReconfirm {
		t.Fatalf("before the rerun: %v", model)
	}
	again := rerunWallet(t, root, prior, RunOptions{Dir: root, GitSHA: "c1", ProvenanceResolved: true})
	model, conf := judgeReqText(t, root, again)
	if model["statement_approval"] != ApprovalReconfirm || model["status"] != FormalCurrent || conf["status"] != FormalCurrent {
		t.Fatalf("after a successful rerun the pending re-approval must stay: model %v conformance %v", model, conf)
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:requirement-baseline-is-approval-record — a fresh checkout with no prior report: the first run already compares with the approved text
func TestReqTextBaselineFreshCheckout(t *testing.T) {
	root, prior := reqTextRepo(t)
	// The approved text differs from the checkout's before any report exists.
	editSpec(t, root, reserveText, reserveEdit)
	first := rerunWallet(t, root, prior, RunOptions{Dir: root, GitSHA: "c1", ProvenanceResolved: true})
	if model, _ := judgeReqText(t, root, first); model["statement_approval"] != ApprovalReconfirm || model["status"] != FormalCurrent {
		t.Fatalf("fresh checkout: %v", model)
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:requirement-baseline-is-approval-record — re-approving the new text (the record's digests rewritten and committed) clears reconfirm without a rerun
func TestReqTextReapprovalClears(t *testing.T) {
	root, prior := reqTextRepo(t)
	editSpec(t, root, reserveText, reserveEdit)
	approve(t, root, ".", walletCheck(t), true)
	if model, _ := judgeReqText(t, root, prior); model["statement_approval"] != FormalCurrent || model["status"] != FormalCurrent {
		t.Fatalf("re-approved text: %v", model)
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:requirement-baseline-is-approval-record — no baseline is no approval: a record without digests (as --write-approvals leaves it), one missing a link, one for another statement, or no record at all, gives reconfirm
func TestReqTextApprovalWithoutBaseline(t *testing.T) {
	cases := map[string]func(t *testing.T, root string){
		"no digests": func(t *testing.T, root string) { approve(t, root, ".", walletCheck(t), false) },
		"missing link": func(t *testing.T, root string) {
			editApprovals(t, root, func(approved map[string]any) {
				delete(approved["Wallet.Credits.cashOut_forfeits_bonus"].(map[string]any)["requirement_digests"].(map[string]any), reqCashOut)
			})
		},
		"other statement": func(t *testing.T, root string) {
			editApprovals(t, root, func(approved map[string]any) {
				approved["Wallet.Credits.cashOut_forfeits_bonus"].(map[string]any)["fingerprint"] = "0000"
			})
		},
		"no record": func(t *testing.T, root string) {
			if err := os.Remove(filepath.Join(root, "formal-approvals.json")); err != nil {
				t.Fatal(err)
			}
		},
		"not a record": func(t *testing.T, root string) { writeFile(t, filepath.Join(root, "formal-approvals.json"), "[]") },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			root, prior := reqTextRepo(t)
			change(t, root)
			if model, _ := judgeReqText(t, root, prior); model["statement_approval"] != ApprovalReconfirm || model["status"] != FormalCurrent {
				t.Errorf("%s: %v", name, model)
			}
		})
	}
}

// editApprovals rewrites root/formal-approvals.json through edit, which
// receives its "approved" object.
func editApprovals(t *testing.T, root string, edit func(approved map[string]any)) {
	t.Helper()
	path := filepath.Join(root, "formal-approvals.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var rec map[string]any
	if err := jsonv1.Unmarshal(data, &rec); err != nil {
		t.Fatal(err)
	}
	edit(rec["approved"].(map[string]any))
	out, err := jsonv1.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, string(out))
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:requirement-baseline-is-approval-record — the baseline is the record as committed: re-approved but not committed still gives reconfirm, committed gives current
func TestReqTextApprovalMustBeCommitted(t *testing.T) {
	root, git := gitWalletRepo(t, true)
	editSpec(t, root, reserveText, reserveEdit)
	git("commit", "-q", "-am", "reword reserve")

	rep, status := runModel(t, walletCheck(t), root, RunOptions{Dir: root}, StatusPass)
	if status != StatusPass || rep.ModelEvidence == nil || rep.ModelEvidence.Commit == "" || rep.ModelEvidence.GitDirty {
		t.Fatalf("check at a clean commit: %s %+v", status, rep)
	}
	rep.File, rep.Formal = filepath.Join(root, "m.md"), "model"
	prior := roundTrip(t, RunReport{Scenarios: []ScenarioReport{rep}})
	judge := func() FormalStaleness {
		got := []ScenarioReport{{File: filepath.Join(root, "m.md"), Status: StatusNotRun}}
		AttachPriorEvidence(got, prior, root, nil)
		return got[0].PriorEvidence[0].Staleness
	}
	approve(t, root, ".", walletCheck(t), true)
	if st := judge(); st.StatementApproval != ApprovalReconfirm {
		t.Errorf("re-approved, not committed: %+v", st)
	}
	git("commit", "-q", "-am", "re-approve reserve")
	if st := judge(); st.StatementApproval != FormalCurrent || st.Status != FormalCurrent {
		t.Errorf("re-approved and committed: %+v", st)
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:requirement-baseline-is-approval-record — the writer adds each linked REQ's digest to the approval record (checked against a digest computed here), keeps every other value as written, is idempotent, and its digests are the ones Rehearse reads
func TestRecordRequirementDigests(t *testing.T) {
	root, prior := reqTextRepo(t)
	file := filepath.Join(root, "formal-approvals.json")
	approve(t, root, ".", walletCheck(t), false)
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if unresolved, err := RecordRequirementDigests(file, ""); err != nil || unresolved != nil {
		t.Fatalf("record: %v %v", unresolved, err)
	}
	written, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var was, now struct {
		Approved map[string]map[string]any `json:"approved"`
	}
	if err := jsonv1.Unmarshal(before, &was); err != nil {
		t.Fatal(err)
	}
	if err := jsonv1.Unmarshal(written, &now); err != nil {
		t.Fatal(err)
	}
	first := now.Approved["Wallet.Credits.cashOut_forfeits_bonus"]
	reserve := "sha256:" + sha256Hex([]byte("#### REQ: reserve\n\n"+reserveText))
	if got := first["requirement_digests"].(map[string]any)[reqReserve]; got != reserve {
		t.Fatalf("reserve digest %v, want %s", got, reserve)
	}
	for decl, entry := range was.Approved {
		delete(now.Approved[decl], "requirement_digests")
		if jsonString(t, now.Approved[decl]) != jsonString(t, entry) {
			t.Errorf("%s changed: %v -> %v", decl, entry, now.Approved[decl])
		}
	}
	if !strings.Contains(string(written), "∀") || strings.Contains(string(written), `\u`) || !strings.HasSuffix(string(written), "}\n") {
		t.Errorf("the values do not read as written:\n%s", written)
	}
	if _, err := RecordRequirementDigests(file, "."); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.ReadFile(file); string(again) != string(written) {
		t.Error("a second run changed the record")
	}
	if model, _ := judgeReqText(t, root, prior); model["statement_approval"] != FormalCurrent {
		t.Fatalf("the written digests are not the ones Rehearse reads: %v", model)
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:requirement-baseline-is-approval-record — a link that does not resolve is never recorded: the writer names it and leaves the record untouched; a record it cannot read is refused
func TestRecordRequirementDigestsRefuses(t *testing.T) {
	root, _ := reqTextRepo(t)
	file := filepath.Join(root, "formal-approvals.json")
	missing := "https://specscore.org/github.com/acme/wallet/spec/features/wallet#req:missing"
	approve(t, root, ".", walletCheck(t, missing), false)
	before, _ := os.ReadFile(file)
	unresolved, err := RecordRequirementDigests(file, "")
	if err != nil || len(unresolved) != 1 || unresolved[0] != "Wallet.Credits.cashOut_forfeits_bonus "+missing {
		t.Fatalf("unresolved link: %v %v", unresolved, err)
	}
	if after, _ := os.ReadFile(file); string(after) != string(before) {
		t.Fatal("a refused record was written")
	}

	for name, body := range map[string]string{
		"not json":      "nope",
		"no approved":   `{"toolchain": "4.36.0"}`,
		"null approved": `{"approved": null}`,
		"no links":      `{"approved": {"D": {"fingerprint": "f"}}}`,
	} {
		writeFile(t, file, body)
		if _, err := RecordRequirementDigests(file, ""); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := RecordRequirementDigests(filepath.Join(root, "absent.json"), ""); err == nil {
		t.Error("a missing record was accepted")
	}
	writeFile(t, file, `{"approved": {}}`)
	if _, err := RecordRequirementDigests(file, "../elsewhere"); err == nil {
		t.Error("a project outside the repository was accepted")
	}
	// Outside Git the record's directory is the root.
	noGit(t)
	plain := t.TempDir()
	writeFile(t, filepath.Join(plain, "formal-approvals.json"), `{"approved": {}}`)
	if unresolved, err := RecordRequirementDigests(filepath.Join(plain, "formal-approvals.json"), ""); err != nil || unresolved != nil {
		t.Fatalf("outside git: %v %v", unresolved, err)
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:requirement-baseline-is-approval-record — the approval record a check names is located from the formal project; none, or one outside the repository, is no baseline
func TestApprovalsPath(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "models", "formal-approvals.json"), "{}")
	str := func(s string) *string { return &s }
	for _, c := range []struct {
		project string
		named   *string
		want    string
	}{
		{"models", str("formal-approvals.json"), "models/formal-approvals.json"},
		{"models", str("../models/new.json"), "models/new.json"},
		{".", str(filepath.Join(root, "models", "formal-approvals.json")), "models/formal-approvals.json"},
		{"models", str("/trusted/formal-approvals.json"), ""},
		{"models", str("../../outside.json"), ""},
		{"models", str(" "), ""},
		{"models", nil, ""},
		{"../x", str("formal-approvals.json"), ""},
	} {
		if got := repoRelative(root, approvalsFile(root, c.project, c.named)); got != c.want {
			t.Errorf("approvals path (%q, %v) = %q, want %q", c.project, c.named, got, c.want)
		}
	}
}

// recordedStaleness returns the statement-approval judgement a live model record
// carries, decoded from its JSON form.
func recordedStaleness(t *testing.T, rep ScenarioReport) map[string]any {
	t.Helper()
	data, err := jsonv1.Marshal(rep.ModelEvidence)
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Staleness map[string]any `json:"staleness"`
	}
	if err := jsonv1.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	return m.Staleness
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:requirement-baseline-is-approval-record — a live run reports statement approval against the approval record: model_proved and reconfirm in the same run when a linked REQ was reworded
func TestReqTextLiveRunReportsStatementApproval(t *testing.T) {
	root, _ := reqTextRepo(t)
	opts := RunOptions{Dir: root, GitSHA: "c1", ProvenanceResolved: true}
	rep, _ := runModel(t, walletCheck(t), root, opts, StatusPass)
	if st := recordedStaleness(t, rep); st["statement_approval"] != FormalCurrent || st["dimension"] != DimensionModelProof {
		t.Fatalf("approved text, live: %v", st)
	}
	editSpec(t, root, reserveText, reserveEdit)
	rep, status := runModel(t, walletCheck(t), root, opts, StatusPass)
	st := recordedStaleness(t, rep)
	if status != StatusPass || rep.EvidenceClass != cci.EvidenceModelProved || st["statement_approval"] != ApprovalReconfirm ||
		!strings.Contains(jsonString(t, st["changes"]), ChangeRequirementText) {
		t.Fatalf("reworded REQ, live: %s %s %v", status, rep.EvidenceClass, st)
	}
	var human strings.Builder
	WriteFormalLines(&human, rep)
	if !strings.Contains(human.String(), "model_proved, result pass") || !strings.Contains(human.String(), "statement approval: re-confirm") {
		t.Fatalf("live human line: %q", human.String())
	}

}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:requirement-baseline-is-approval-record — the reusable workflow's trusted record (an absolute path outside the checkout) is the baseline: snapshotted at record time, so excluded runs judge against it, and Sol's sequence still gives reconfirm
func TestReqTextTrustedRecordOutsideRepo(t *testing.T) {
	root, _ := reqTextRepo(t)
	if err := os.Remove(filepath.Join(root, "formal-approvals.json")); err != nil {
		t.Fatal(err)
	}
	trusted := filepath.Join(t.TempDir(), "trusted", "formal-approvals.json")
	approveAt(t, trusted, root, ".", walletCheck(t), true)
	check := mutateJSON(t, walletCheck(t), func(m map[string]any) { m["approvals"] = trusted })
	opts := RunOptions{Dir: root, GitSHA: "c1", ProvenanceResolved: true}
	run := func() RunReport {
		t.Helper()
		rep, status := runModel(t, check, root, opts, StatusPass)
		if status != StatusPass {
			t.Fatalf("check: %s %q", status, rep.Detail)
		}
		rep.File, rep.Formal = filepath.Join(root, "m.md"), "model"
		return roundTrip(t, RunReport{Scenarios: []ScenarioReport{rep}})
	}
	judge := func(prior RunReport) FormalStaleness {
		t.Helper()
		got := []ScenarioReport{{File: filepath.Join(root, "m.md"), Status: StatusNotRun}}
		AttachPriorEvidence(got, prior, root, nil)
		return got[0].PriorEvidence[0].Staleness
	}
	first := run()
	if st := judge(first); st.StatementApproval != FormalCurrent || st.Status != FormalCurrent {
		t.Fatalf("approved through the trusted record: %+v", st)
	}
	editSpec(t, root, reserveText, reserveEdit)
	if st := judge(first); st.StatementApproval != ApprovalReconfirm {
		t.Fatalf("reworded: %+v", st)
	}
	again := run()
	if st := recordedStaleness(t, again.Scenarios[0]); st["statement_approval"] != ApprovalReconfirm {
		t.Fatalf("rerun, live: %v", st)
	}
	if st := judge(again); st.StatementApproval != ApprovalReconfirm || st.Status != FormalCurrent {
		t.Fatalf("Sol's sequence with the trusted record: %+v", st)
	}
	// The trusted record is re-approved and the check runs again: current.
	approveAt(t, trusted, root, ".", walletCheck(t), true)
	if st := judge(run()); st.StatementApproval != FormalCurrent {
		t.Fatalf("re-approved trusted record, rerun: %+v", st)
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:requirement-baseline-is-approval-record — no baseline is reported as requirement_baseline_missing, not as a requirement text change; a changed text keeps requirement_text
func TestReqTextBaselineMissingReason(t *testing.T) {
	root, prior := reqTextRepo(t)
	approve(t, root, ".", walletCheck(t), false)
	model, _ := judgeReqText(t, root, prior)
	if model["statement_approval"] != ApprovalReconfirm || model["reason"] != "requirement_baseline_missing" ||
		strings.Contains(jsonString(t, model["changes"]), ChangeRequirementText) {
		t.Fatalf("no digests: %v", model)
	}
	rep, _ := runModel(t, walletCheck(t), root, RunOptions{Dir: root, GitSHA: "c1", ProvenanceResolved: true}, StatusPass)
	if st := recordedStaleness(t, rep); st["statement_approval"] != ApprovalReconfirm || st["reason"] != "requirement_baseline_missing" {
		t.Fatalf("no digests, live: %v", st)
	}
	var human strings.Builder
	WriteFormalLines(&human, rep)
	if !strings.Contains(human.String(), "requirement_baseline_missing") || strings.Contains(human.String(), "changed: requirement_text") {
		t.Fatalf("no digests, live line: %q", human.String())
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:requirement-baseline-is-approval-record — a live check with a declaration not approved as it stands reads reconfirm (declaration_not_approved); one that names no approval record has no baseline
func TestLiveStatementApprovalEdges(t *testing.T) {
	root, _ := reqTextRepo(t)
	opts := RunOptions{Dir: root, GitSHA: "c1", ProvenanceResolved: true}
	unapproved := mutateJSON(t, walletCheck(t), func(m map[string]any) { firstDecl(m)["approved_fingerprint"] = nil })
	rep, _ := runModel(t, unapproved, root, opts, StatusPass)
	if st := recordedStaleness(t, rep); rep.EvidenceClass != cci.EvidenceProposedUnapproved ||
		st["statement_approval"] != ApprovalReconfirm || st["reason"] != ReasonDeclarationNotApproved {
		t.Fatalf("unapproved declaration: %s %v", rep.EvidenceClass, st)
	}
	unnamed := mutateJSON(t, walletCheck(t), func(m map[string]any) { m["approvals"] = nil })
	rep, _ = runModel(t, unnamed, root, opts, StatusPass)
	if st := recordedStaleness(t, rep); st["statement_approval"] != ApprovalReconfirm || st["reason"] != ReasonRequirementBaselineMissing {
		t.Fatalf("no approval record named: %v", st)
	}
}

// gitWalletRepo builds a real Git repository holding the wallet Lean project
// and Feature, with the approval record (digests included) when withRecord,
// committed. git runs a git command in it.
func gitWalletRepo(t *testing.T, withRecord bool) (string, func(args ...string)) {
	t.Helper()
	root := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", root, "-c", "user.name=T", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q")
	git("remote", "add", "origin", "git@github.com:acme/wallet.git")
	makeLeanProject(t, root, ".")
	leanLinks(t, root, "WalletLinks.lean", reqReserve, reqCashOut)
	writeFile(t, filepath.Join(root, "spec", "features", "wallet", "README.md"), walletSpec)
	writeFile(t, filepath.Join(root, "go", "a.go"), "package a\n")
	if withRecord {
		approve(t, root, ".", walletCheck(t), true)
	}
	git("add", "-A")
	git("commit", "-q", "-m", "approved")
	return root, git
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:requirement-baseline-is-approval-record — a live run judges a record in the repository as committed, as an excluded run does: digests written but not committed, or a record never committed, are no approval (PR #268 review, major 1)
func TestReqTextLiveUsesCommittedRecord(t *testing.T) {
	root, git := gitWalletRepo(t, true)
	editSpec(t, root, reserveText, reserveEdit)
	git("commit", "-q", "-am", "reword reserve, Markdown only")
	live := func() map[string]any {
		t.Helper()
		rep, status := runModel(t, walletCheck(t), root, RunOptions{Dir: root}, StatusPass)
		if status != StatusPass {
			t.Fatalf("check: %s %q", status, rep.Detail)
		}
		return recordedStaleness(t, rep)
	}
	if st := live(); st["statement_approval"] != ApprovalReconfirm {
		t.Fatalf("reworded, live: %v", st)
	}
	if unresolved, err := RecordRequirementDigests(filepath.Join(root, "formal-approvals.json"), ""); err != nil || unresolved != nil {
		t.Fatalf("writer: %v %v", unresolved, err)
	}
	if st := live(); st["statement_approval"] != ApprovalReconfirm {
		t.Errorf("digests written, not committed, live: %v", st)
	}
	git("commit", "-q", "-am", "re-approve reserve")
	if st := live(); st["statement_approval"] != FormalCurrent {
		t.Errorf("re-approved and committed, live: %v", st)
	}

	fresh, _ := gitWalletRepo(t, false)
	approve(t, fresh, ".", walletCheck(t), true)
	rep, _ := runModel(t, walletCheck(t), fresh, RunOptions{Dir: fresh}, StatusPass)
	if st := recordedStaleness(t, rep); st["statement_approval"] != ApprovalReconfirm || st["reason"] != ReasonRequirementBaselineMissing {
		t.Errorf("record never committed, live: %v", st)
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:requirement-baseline-is-approval-record — a model definition changed under an approved theorem (same fingerprint, new model digest, old approved_model): the live run reads declaration_not_approved and so does every excluded run; the old digests are no baseline (PR #268 review, major 2)
func TestReqTextModelChangeKeepsRejection(t *testing.T) {
	root, _ := reqTextRepo(t)
	opts := RunOptions{Dir: root, GitSHA: "c1", ProvenanceResolved: true}
	changed := mutateJSON(t, walletCheck(t), func(m map[string]any) {
		d := firstDecl(m)
		d["model"] = "model-after-body-change"
		d["violations"] = []any{"model-changed-since-approval"}
		d["result"] = "fail"
		m["result"] = "fail"
	})
	rep, _ := runModel(t, changed, root, opts, StatusFail)
	if st := recordedStaleness(t, rep); st["statement_approval"] != ApprovalReconfirm || st["reason"] != ReasonDeclarationNotApproved {
		t.Fatalf("live: %v", st)
	}
	rep.File, rep.Formal = filepath.Join(root, "m.md"), "model"
	prior := roundTrip(t, RunReport{Scenarios: []ScenarioReport{rep}})
	got := []ScenarioReport{{File: filepath.Join(root, "m.md"), Status: StatusNotRun}}
	AttachPriorEvidence(got, prior, root, nil)
	if st := got[0].PriorEvidence[0].Staleness; st.StatementApproval != ApprovalReconfirm || st.Reason != ReasonDeclarationNotApproved {
		t.Fatalf("excluded: %+v", st)
	}
}

// The writer replaces the record atomically; a failed replacement is reported
// and leaves the record as it was.
func TestRecordRequirementDigestsWriteFails(t *testing.T) {
	root, _ := reqTextRepo(t)
	file := filepath.Join(root, "formal-approvals.json")
	approve(t, root, ".", walletCheck(t), false)
	before, _ := os.ReadFile(file)
	swap(t, &writeFileAtomicFn, func(string, []byte) error { return os.ErrPermission })
	if _, err := RecordRequirementDigests(file, ""); err == nil {
		t.Fatal("a failed write was not reported")
	}
	if after, _ := os.ReadFile(file); string(after) != string(before) {
		t.Fatal("the record changed")
	}
}
