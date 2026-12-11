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
// checkEvidenceAuthority and isValidEvidenceClass are unchanged since then.
func preFormalIngest(report runReport) (facts []string, rejected []string) {
	for _, sc := range report.Scenarios {
		if sc.Status != "pass" && sc.Status != "fail" {
			continue
		}
		if msg := checkEvidenceAuthority(sc.EvidenceClass, sc.EvidenceAuthority); msg != "" {
			rejected = append(rejected, filepath.Base(sc.File)+": "+msg)
			continue
		}
		for _, ref := range sc.Verifies {
			facts = append(facts, ref+" "+sc.Status)
		}
	}
	return facts, rejected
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
