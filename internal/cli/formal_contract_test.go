package cli

// The formal contract end to end, on one small nested project (review of
// #265, tip): a Lean provider output — derived from the recorded checker
// report, with its project and links rewritten for this layout — runs through
// `code deps --check` and Rehearse. It pins the output's field names as
// Rehearse records them, the project binding, where a link resolves and the
// digest of the text it names.

import (
	"crypto/sha256"
	"encoding/hex"
	jsonv1 "encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/specscore/specscore-cli/pkg/sourceref"
)

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:model-proved-derived-not-supplied — a provider output for a nested project's formal model: code deps and Rehearse resolve its link to the same REQ, the one in the declaration's project, and Rehearse records the contract's fields
func TestFormalContract_NestedProject(t *testing.T) {
	const link = "feature/wallet#req:reserve"
	const section = "#### REQ: reserve\n\nPayments reserve the paid balance first."
	recorded, err := os.ReadFile(filepath.Join("..", "rehearse", "runner", "testdata", "formal", "lean-check-pass-kernel-report.json"))
	if err != nil {
		t.Fatal(err)
	}
	var output map[string]any
	if err := jsonv1.Unmarshal(recorded, &output); err != nil {
		t.Fatal(err)
	}
	output["project"] = "services/payments/model"
	for _, d := range output["declarations"].([]any) {
		d.(map[string]any)["formalizes"] = []any{link}
	}
	derived, err := jsonv1.Marshal(output)
	if err != nil {
		t.Fatal(err)
	}
	outputFile := filepath.Join(t.TempDir(), "check.json")
	if err := os.WriteFile(outputFile, derived, 0o644); err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	for name, content := range map[string]string{
		// The same short link names a REQ here, with other text: the decoy.
		"spec/features/wallet/README.md":                   "# Feature: wallet\n\n## Requirements\n\n#### REQ: reserve\n\nThe root text.\n",
		"services/payments/specscore.yaml":                 "project:\n  title: payments\nformal:\n  lean4:\n    projects:\n      - services/payments/model\n",
		"services/payments/spec/features/wallet/README.md": "# Feature: wallet\n\n## Requirements\n\n" + section + "\n",
		"services/payments/model/lean-toolchain":           "leanprover/lean4:v4.36.0\n",
		"services/payments/model/lake-manifest.json":       `{"version":"1.1.0","packages":[]}`,
		"services/payments/model/lakefile.toml":            "name = \"payments\"\n",
		"services/payments/model/Wallet.lean":              "/-- Reserving.\n-- " + "specscore:formalizes " + link + "\n-/\ntheorem reserve : True := trivial\n",
		"tests/model.md": "# Rehearse: model\n\n**Verifies:** wallet#ac:model-sound\n**Formal:** model\n**Evidence-Output:** check.json\n\n" +
			"```bash\ncp '" + outputFile + "' check.json\n```\n",
	} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitInitWithCommit(t, root)
	runGit(t, root, "remote", "add", "origin", "git@github.com:acme/mono.git")
	runGit(t, root, "add", "-A")
	runGit(t, root, "commit", "-q", "-m", "nested")
	t.Chdir(root)

	// code deps checks the link from the Lean file, in the payments project.
	out, _, err := runCode(t, "deps", "--path=services/payments/model/*.lean", "--check")
	if err != nil || !strings.Contains(out, "formalizes:\n  spec/features/wallet#req:reserve\n    services/payments/model/Wallet.lean:2\n") {
		t.Fatalf("code deps: %v\n%s", err, out)
	}
	ref, err := sourceref.ParseReference("specscore:" + link)
	if err != nil {
		t.Fatal(err)
	}
	paymentsKey := sourceref.ProjectResolvers("", ".")("services/payments/model/Wallet.lean").TargetKey(ref)
	if !strings.HasSuffix(paymentsKey, "/services/payments/spec/features/wallet#req:reserve") {
		t.Fatalf("code deps resolves the link to %s", paymentsKey)
	}

	// Rehearse binds the output to the configured project and digests the
	// same REQ.
	report := filepath.Join(t.TempDir(), "latest.json")
	if out, _, err := runRehearseCmd(t, "run", "--report-out", report, "tests"); err != nil ||
		!strings.Contains(out, "model evidence: model_proved, result pass") {
		t.Fatalf("rehearse: %v\n%s", err, out)
	}
	data, err := os.ReadFile(report)
	if err != nil {
		t.Fatal(err)
	}
	var persisted struct {
		Scenarios []struct {
			ModelEvidence struct {
				Inputs map[string]jsonv1.RawMessage `json:"inputs"`
			} `json:"model_evidence"`
		} `json:"scenarios"`
	}
	if err := jsonv1.Unmarshal(data, &persisted); err != nil || len(persisted.Scenarios) != 1 {
		t.Fatalf("report: %v\n%s", err, data)
	}
	inputs := persisted.Scenarios[0].ModelEvidence.Inputs
	for _, key := range []string{"provider", "project", "source_digest", "toolchain_pin", "dependency_manifest_digest", "fingerprints", "model_digests", "requirement_digests"} {
		if _, ok := inputs[key]; !ok {
			t.Errorf("inputs lack %q: %s", key, data)
		}
	}
	if string(inputs["project"]) != `"services/payments/model"` || string(inputs["provider"]) != `"lean4"` {
		t.Errorf("inputs name %s / %s", inputs["provider"], inputs["project"])
	}
	var digests map[string]map[string]string
	if err := jsonv1.Unmarshal(inputs["requirement_digests"], &digests); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(section))
	if got := digests["Wallet.Credits.cashOut_forfeits_bonus"][link]; got != "sha256:"+hex.EncodeToString(sum[:]) {
		t.Errorf("digest %q is not the payments section's", got)
	}
}
