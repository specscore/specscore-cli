package cli

import (
	"net"
	"os"
	"path/filepath"
	"testing"
)

var testMainCCIDir string

// TestMain makes the CLI test suite offline-by-default for template fetches
// and isolates process-wide CCI env vars into an ephemeral temp directory.
//
// The `… new` scaffolders fetch their template from the gallery
// (cli-template-runtime-fetch); pointing SPECSCORE_TEMPLATE_BASE_URL at a
// closed local port makes every bare scaffold fail fast (connection refused)
// and fall back to the embedded scaffolder — the pre-fetch behaviour the
// existing tests assert. Tests that exercise the fetch path override
// SPECSCORE_TEMPLATE_BASE_URL themselves via t.Setenv.
func TestMain(m *testing.M) {
	if _, ok := os.LookupEnv("SPECSCORE_TEMPLATE_BASE_URL"); !ok {
		base := "http://127.0.0.1:0"
		// Reserve then immediately release a port so connections to it are
		// refused promptly rather than timing out.
		if l, err := net.Listen("tcp", "127.0.0.1:0"); err == nil {
			base = "http://" + l.Addr().String()
			_ = l.Close()
		}
		_ = os.Setenv("SPECSCORE_TEMPLATE_BASE_URL", base)
	}
	// Make `agent setup` skill-copying offline-by-default: stub the bundle
	// download to return nothing, so instruction-file tests don't hit GitHub.
	// Tests exercising skill copying override fetchSkillBundleFn themselves.
	fetchSkillBundleFn = func(string) ([]skillFile, error) { return nil, nil }
	if cciTmp, err := os.MkdirTemp("", "specscore-cli-test-cci-*"); err == nil {
		testMainCCIDir = cciTmp
		_ = os.Setenv("WB_CCI_DIR", cciTmp)
		_ = os.Setenv("WB_CCI_LEDGER", filepath.Join(cciTmp, "ledger.jsonl"))
		_ = os.Setenv("CODEGRAPH_CCI_DIR", "")
	}
	code := m.Run()
	if testMainCCIDir != "" {
		_ = os.RemoveAll(testMainCCIDir)
	}
	os.Exit(code)
}
