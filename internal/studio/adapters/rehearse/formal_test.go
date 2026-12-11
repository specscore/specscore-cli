package rehearse

import (
	jsonv1 "encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/specscore/specscore-cli/internal/studio/fact"
)

// formalRepo holds a report recorded from a real Rehearse run of the
// lean-wallet example (trimmed to one declaration), with an unapproved model
// check and an excluded scenario added: a passing model_proved check, a
// failing proposed_unapproved check, a passing conformance scenario and a
// not-run scenario.
const formalRepo = "testdata/formalrepo"

const formalReportSHA = "cbc12b7473e6422880e2196082d03a56c21618f9"

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:model-evidence-sets-no-implementation-status — model checks yield no verified-behavior facts and no warnings; the conformance scenario is ingested as ordinary verification
func TestIngest_FormalReport(t *testing.T) {
	stubGitProvenance(t, formalReportSHA, false)
	facts, warnings := New().Ingest(formalRepo)
	if len(warnings) != 0 {
		t.Fatalf("warnings: %+v", warnings)
	}
	const conf = "spec/features/credit-wallet/_tests/conformance.md"
	want := []fact.Fact{
		verifiedFact("#credit-wallet#ac:reservations", "verified-by", conf, reportPath, "2026-12-11T09:00:00Z"),
		verifiedFact("#credit-wallet#ac:reservations", "has-verification-status", "pass", reportPath, "2026-12-11T09:00:00Z"),
		verifiedFact("#credit-wallet#ac:cash-outs", "verified-by", conf, reportPath, "2026-12-11T09:00:00Z"),
		verifiedFact("#credit-wallet#ac:cash-outs", "has-verification-status", "pass", reportPath, "2026-12-11T09:00:00Z"),
	}
	if fmt.Sprint(facts) != fmt.Sprint(want) {
		t.Fatalf("facts:\n got %+v\nwant %+v", facts, want)
	}
}

// preFormalIngest is the scenario loop of Ingest as it was before formal
// evidence existed (specscore-cli 7997615a): no knowledge of the formal field.
// isValidEvidenceClass is unchanged since then.
func preFormalIngest(report runReport) (facts []string, rejected []string) {
	for _, sc := range report.Scenarios {
		if sc.Status != "pass" && sc.Status != "fail" {
			continue
		}
		if msg := preFormalCheckEvidenceAuthority(sc.EvidenceClass, sc.EvidenceAuthority); msg != "" {
			rejected = append(rejected, filepath.Base(sc.File)+": "+msg)
			continue
		}
		for _, ref := range sc.Verifies {
			facts = append(facts, ref+" "+sc.Status)
		}
	}
	return facts, rejected
}

// preFormalCheckEvidenceAuthority is checkEvidenceAuthority as of
// specscore-cli 7997615a, before it learned to refuse a model_proved authority.
func preFormalCheckEvidenceAuthority(evidenceClass, evidenceAuthority string) string {
	if evidenceClass != "" {
		if !isValidEvidenceClass(evidenceClass) {
			return fmt.Sprintf("invalid evidence_class %q", evidenceClass)
		}
		if evidenceClass == "ai_inferred" {
			return "unapproved ai_inferred evidence cannot emit verified-behavior facts"
		}
	}
	if evidenceAuthority == "discovered_candidate" || evidenceAuthority == "proposed_unapproved" {
		return fmt.Sprintf("unapproved %s evidence cannot emit verified-behavior facts", evidenceAuthority)
	}
	return ""
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:model-evidence-sets-no-implementation-status — a model_proved authority yields no verified-behavior facts even when the formal field is absent, in a scenario or at report level (review finding 5)
func TestIngest_ModelProvedAuthorityWithoutFormal(t *testing.T) {
	stubGitProvenance(t, "abc123", false)
	for name, body := range map[string]string{
		"scenario": `{"git_sha":"abc123","started_at":"2026-01-02T03:04:05Z","scenarios":[
			{"file":"m.md","status":"pass","verifies":["x#ac:y"],"evidence_class":"verification_evidence","evidence_authority":"model_proved"}]}`,
		"report": `{"git_sha":"abc123","evidence_class":"verification_evidence","evidence_authority":"model_proved","started_at":"2026-01-02T03:04:05Z",
			"scenarios":[{"file":"s.md","status":"pass","verifies":["x#ac:y"]}]}`,
	} {
		old := osReadFileFn
		osReadFileFn = func(string) ([]byte, error) { return []byte(body), nil }
		facts, warnings := New().Ingest(goodRepo)
		osReadFileFn = old
		if len(facts) != 0 || len(warnings) != 1 || !strings.Contains(warnings[0].Message, "model_proved") {
			t.Errorf("%s: facts=%+v warnings=%+v", name, facts, warnings)
		}
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:model-evidence-sets-no-implementation-status — a scenario carrying a model record, or a model class, yields no verified-behavior facts even without the formal field (second review, finding 4)
func TestIngest_ModelRecordWithoutFormal(t *testing.T) {
	stubGitProvenance(t, "abc123", false)
	for name, sc := range map[string]string{
		"model record":                  `"model_evidence":{"about":"formal_model"},"evidence_class":"verification_evidence"`,
		"empty model record":            `"model_evidence":{}`,
		"proposed_unapproved class":     `"evidence_class":"proposed_unapproved"`,
		"model_proved class":            `"evidence_class":"model_proved"`,
		"proposed_unapproved authority": `"evidence_authority":"proposed_unapproved"`,
	} {
		body := `{"git_sha":"abc123","started_at":"2026-01-02T03:04:05Z","scenarios":[
			{"file":"m.md","status":"pass","verifies":["x#ac:y"],` + sc + `},
			{"file":"ok.md","status":"pass","verifies":["x#ac:ok"]}]}`
		old := osReadFileFn
		osReadFileFn = func(string) ([]byte, error) { return []byte(body), nil }
		facts, _ := New().Ingest(goodRepo)
		osReadFileFn = old
		for _, f := range facts {
			if f.Object == "m.md" || f.Subject == "#x#ac:y" {
				t.Errorf("%s: emitted %+v", name, f)
			}
		}
		if len(facts) != 2 {
			t.Errorf("%s: the ordinary scenario still reads: %+v", name, facts)
		}
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:older-reader-rejects-model-proved — the validation that predates model_proved rejects both model records and still reads the conformance and older-format records
func TestPreFormalReaderRejectsModelRecords(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(formalRepo, reportPath))
	if err != nil {
		t.Fatal(err)
	}
	var report runReport
	if err := jsonv1.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	if msg := checkEvidenceAuthority(report.EvidenceClass, report.EvidenceAuthority); msg != "" {
		t.Fatalf("the run-level class excludes model evidence: %s", msg)
	}
	facts, rejected := preFormalIngest(report)
	if len(rejected) != 2 ||
		rejected[0] != `formal-model-sound.md: invalid evidence_class "model_proved"` ||
		!strings.HasPrefix(rejected[1], "formal-model-unapproved.md: invalid evidence_class") {
		t.Fatalf("model records must be rejected by an older reader: %v", rejected)
	}
	if fmt.Sprint(facts) != "[credit-wallet#ac:reservations pass credit-wallet#ac:cash-outs pass]" {
		t.Fatalf("conformance still reads: %v", facts)
	}

	// An older-format report (no formal fields) reads the same either way.
	old, err := os.ReadFile(filepath.Join(goodRepo, reportPath))
	if err != nil {
		t.Fatal(err)
	}
	var oldReport runReport
	if err := jsonv1.Unmarshal(old, &oldReport); err != nil {
		t.Fatal(err)
	}
	oldFacts, oldRejected := preFormalIngest(oldReport)
	stubGitProvenance(t, oldReport.GitSHA, false)
	newFacts, _ := New().Ingest(goodRepo)
	if len(oldRejected) != 0 || len(newFacts) != 2*len(oldFacts) {
		t.Fatalf("older-format record: pre-formal %d facts %v rejected, current %d facts", len(oldFacts), oldRejected, len(newFacts))
	}
}

// An older reader reads a report carrying requirement digests and a statement
// approval exactly as it reads one without them: the new fields add no fact
// and reject nothing more.
func TestPreFormalReaderIgnoresRequirementText(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(formalRepo, reportPath))
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := jsonv1.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	const link = "https://specscore.org/github.com/specscore/specscore/spec/features/credit-wallet#req:cash-out-forfeits-bonus"
	digests := map[string]any{"Wallet.Credits.cashOut_forfeits_bonus": map[string]any{link: "sha256:" + strings.Repeat("0", 64)}}
	for _, s := range raw["scenarios"].([]any) {
		sc := s.(map[string]any)
		if me, ok := sc["model_evidence"].(map[string]any); ok {
			me["inputs"].(map[string]any)["requirement_digests"] = digests
		}
		if sc["status"] == "not-run" {
			sc["prior_evidence"] = []any{map[string]any{
				"formal": "model", "commit": formalReportSHA, "result": "pass", "evidence_class": "model_proved",
				"staleness": map[string]any{"dimension": "model", "status": "current", "changes": []any{"requirement_text"}, "statement_approval": "reconfirm"},
				"inputs":    map[string]any{"provider": "lean4", "requirement_digests": digests},
			}}
		}
	}
	carrying, err := jsonv1.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(carrying), `"requirement_digests"`) || !strings.Contains(string(carrying), `"statement_approval":"reconfirm"`) {
		t.Fatal("the fixture does not carry the new fields")
	}
	var plain, withNew runReport
	if err := jsonv1.Unmarshal(data, &plain); err != nil {
		t.Fatal(err)
	}
	if err := jsonv1.Unmarshal(carrying, &withNew); err != nil {
		t.Fatalf("an older reader fails on the new fields: %v", err)
	}
	plainFacts, plainRejected := preFormalIngest(plain)
	facts, rejected := preFormalIngest(withNew)
	if fmt.Sprint(facts) != fmt.Sprint(plainFacts) || fmt.Sprint(rejected) != fmt.Sprint(plainRejected) {
		t.Fatalf("new fields changed what an older reader reads: %v %v, want %v %v", facts, rejected, plainFacts, plainRejected)
	}

	// The current reader, through its own decoding, reads them the same way.
	stubGitProvenance(t, formalReportSHA, false)
	wantFacts, wantWarnings := New().Ingest(formalRepo)
	old := osReadFileFn
	osReadFileFn = func(string) ([]byte, error) { return carrying, nil }
	defer func() { osReadFileFn = old }()
	gotFacts, gotWarnings := New().Ingest(formalRepo)
	if len(gotWarnings) != 0 || fmt.Sprint(gotFacts) != fmt.Sprint(wantFacts) || fmt.Sprint(gotWarnings) != fmt.Sprint(wantWarnings) {
		t.Fatalf("current reader: %v %v, want %v %v", gotFacts, gotWarnings, wantFacts, wantWarnings)
	}
}
