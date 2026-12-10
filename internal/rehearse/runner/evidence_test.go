package runner

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/specscore/specscore-cli/internal/rehearse/blocks"
	"github.com/specscore/specscore-cli/pkg/cci"
)

func TestIsValidEvidenceClassAndValidateAuthority(t *testing.T) {
	for _, valid := range []string{
		EvidenceClassAuthoritativeSpec,
		EvidenceClassDeterministicFact,
		EvidenceClassAIInferred,
		EvidenceClassObservedRuntime,
		EvidenceClassVerificationEvidence,
	} {
		if !IsValidEvidenceClass(valid) {
			t.Errorf("IsValidEvidenceClass(%q) = false, want true", valid)
		}
	}
	if IsValidEvidenceClass("unknown_class") {
		t.Error("IsValidEvidenceClass(unknown_class) = true, want false")
	}

	// Unknown evidence_class rejected.
	if err := ValidateEvidenceAuthority("pending", "made_up", "", false); err == nil {
		t.Error("expected error for invalid evidence_class")
	}

	// Unapproved discovered/proposed cannot be stamped verification_evidence or deterministically_verified.
	for _, status := range []string{"discovered", "proposed", cci.EvidenceDiscoveredCandidate, cci.EvidenceProposedUnapproved} {
		if err := ValidateEvidenceAuthority(status, EvidenceClassVerificationEvidence, "", false); err == nil {
			t.Errorf("expected rejection for unapproved %q + verification_evidence", status)
		}
		if err := ValidateEvidenceAuthority(status, "", cci.EvidenceDeterministicallyVerified, false); err == nil {
			t.Errorf("expected rejection for unapproved %q + deterministically_verified", status)
		}
		// Explicit human approval allows promotion.
		if err := ValidateEvidenceAuthority(status, EvidenceClassVerificationEvidence, cci.EvidenceDeterministicallyVerified, true); err != nil {
			t.Errorf("expected humanApproved=true to allow %q promotion: %v", status, err)
		}
	}

	// ai_inferred cannot be stamped deterministically_verified without human approval.
	if err := ValidateEvidenceAuthority("pending", EvidenceClassAIInferred, cci.EvidenceDeterministicallyVerified, false); err == nil {
		t.Error("expected rejection for ai_inferred + deterministically_verified without approval")
	}

	// deterministically_verified requires verification_evidence when class is set.
	if err := ValidateEvidenceAuthority("pending", EvidenceClassObservedRuntime, cci.EvidenceDeterministicallyVerified, true); err == nil {
		t.Error("expected rejection for observed_runtime + deterministically_verified")
	}
}

func TestRunStrict_CoversInconclusiveAndAuthorityViolations(t *testing.T) {
	t.Run("clean provenance passes with verification_evidence", func(t *testing.T) {
		stubExecCommand(t, "abc1234", false)
		dir := t.TempDir()
		file := filepath.Join(dir, "ok.md")
		writeFile(t, file, "**Verifies:** demo#ac:ok\n\n```bash\necho hi\n```\n")

		reports := RunStrict(bashRegistry(), []string{file}, RunOptions{})
		if len(reports) != 1 || reports[0].Status != StatusPass {
			t.Fatalf("got %+v, want StatusPass", reports)
		}
		if reports[0].EvidenceClass != EvidenceClassVerificationEvidence ||
			reports[0].EvidenceAuthority != cci.EvidenceDeterministicallyVerified {
			t.Fatalf("evidence = (%q, %q)", reports[0].EvidenceClass, reports[0].EvidenceAuthority)
		}
	})

	t.Run("missing binary yields inconclusive", func(t *testing.T) {
		noLookPath(t)
		stubExecCommand(t, "abc1234", false)
		reg := blocks.NewRegistry(binaryBlock{
			fakeBlock: fakeBlock{kind: "hurl", run: func(blocks.StepCtx) blocks.StepResult {
				return blocks.StepResult{Status: blocks.StatusPass}
			}},
			binary: "hurl",
		})
		file := filepath.Join(t.TempDir(), "h.md")
		writeFile(t, file, "```hurl\nGET http://example.com\n```\n")

		reports := RunStrict(reg, []string{file}, RunOptions{Dir: filepath.Dir(file)})
		if reports[0].Status != StatusInconclusive || !strings.Contains(reports[0].Detail, `"hurl"`) {
			t.Fatalf("got %+v, want inconclusive naming hurl", reports[0])
		}
		if CountInconclusive(reports) != 1 {
			t.Errorf("CountInconclusive = %d, want 1", CountInconclusive(reports))
		}
	})

	t.Run("unknown git provenance yields inconclusive", func(t *testing.T) {
		stubExecCommand(t, "", false)
		file := filepath.Join(t.TempDir(), "ok.md")
		writeFile(t, file, "```bash\necho hi\n```\n")

		reports := RunStrict(bashRegistry(), []string{file}, RunOptions{Dir: filepath.Dir(file)})
		if reports[0].Status != StatusInconclusive || !strings.Contains(reports[0].Detail, "unknown git provenance") {
			t.Fatalf("got %+v, want inconclusive unknown git provenance", reports[0])
		}
	})

	t.Run("dirty worktree yields inconclusive", func(t *testing.T) {
		stubExecCommand(t, "abc1234", true)
		file := filepath.Join(t.TempDir(), "ok.md")
		writeFile(t, file, "```bash\necho hi\n```\n")

		reports := RunStrict(bashRegistry(), []string{file}, RunOptions{Dir: filepath.Dir(file)})
		if reports[0].Status != StatusInconclusive || !strings.Contains(reports[0].Detail, "dirty git worktree") {
			t.Fatalf("got %+v, want inconclusive dirty worktree", reports[0])
		}
	})

	t.Run("unapproved proposed scenario yields inconclusive in strict mode", func(t *testing.T) {
		stubExecCommand(t, "abc1234", false)
		file := filepath.Join(t.TempDir(), "prop.md")
		writeFile(t, file, "**Status:** proposed\n\n```bash\necho hi\n```\n")

		reports := RunStrict(bashRegistry(), []string{file}, RunOptions{})
		if reports[0].Status != StatusInconclusive || !strings.Contains(reports[0].Detail, "requires human approval") {
			t.Fatalf("got %+v, want inconclusive requiring human approval", reports[0])
		}
		if reports[0].EvidenceClass != EvidenceClassAIInferred || reports[0].EvidenceAuthority != cci.EvidenceProposedUnapproved {
			t.Errorf("evidence = (%q, %q)", reports[0].EvidenceClass, reports[0].EvidenceAuthority)
		}
	})

	t.Run("discovered scenario gets discovered_candidate authority", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "disc.md")
		writeFile(t, file, "**Status:** discovered\n\n```bash\necho hi\n```\n")

		reports := Run(bashRegistry(), []string{file})
		if reports[0].EvidenceClass != EvidenceClassAIInferred || reports[0].EvidenceAuthority != cci.EvidenceDiscoveredCandidate {
			t.Fatalf("evidence = (%q, %q)", reports[0].EvidenceClass, reports[0].EvidenceAuthority)
		}
	})

	t.Run("authority violation in scenario metadata fails closed", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "forged.md")
		writeFile(t, file, "**Status:** proposed\n**Evidence-Class:** verification_evidence\n\n```bash\necho hi\n```\n")

		reports := Run(bashRegistry(), []string{file})
		if reports[0].Status != StatusInconclusive || !strings.Contains(reports[0].Detail, "authority violation") {
			t.Fatalf("got %+v, want inconclusive authority violation", reports[0])
		}
	})
}

func TestRenderHuman_And_DeriveRunEvidence_Inconclusive(t *testing.T) {
	var buf bytes.Buffer
	RenderHuman(&buf, []ScenarioReport{
		{File: "inc.md", Status: StatusInconclusive, Verifies: []string{"x#ac:1"}, Detail: "missing hurl"},
	})
	out := buf.String()
	if !strings.Contains(out, "inconclusive") || !strings.Contains(out, "    missing hurl") || !strings.Contains(out, "1 inconclusive") {
		t.Fatalf("RenderHuman inconclusive output unexpected:\n%s", out)
	}

	if got := CountInconclusive([]ScenarioReport{{Status: StatusPass}, {Status: StatusInconclusive}}); got != 1 {
		t.Errorf("CountInconclusive = %d, want 1", got)
	}

	// Cover deriveRunEvidence branches via WriteReport.
	dir := t.TempDir()
	outPath := filepath.Join(dir, "rep.json")
	stubExecCommand(t, "abc1234", false)

	// Failing scenario -> verification_evidence without deterministically_verified.
	if err := WriteReport(outPath, "v1", time.Now(), []ScenarioReport{{Status: StatusFail}}, dir); err != nil {
		t.Fatal(err)
	}
	// AI inferred scenario -> ai_inferred.
	if err := WriteReport(outPath, "v1", time.Now(), []ScenarioReport{{Status: StatusPass, EvidenceClass: EvidenceClassAIInferred}}, dir); err != nil {
		t.Fatal(err)
	}
	// No-steps only -> empty evidence.
	if err := WriteReport(outPath, "v1", time.Now(), []ScenarioReport{{Status: StatusNoSteps}}, dir); err != nil {
		t.Fatal(err)
	}
}
