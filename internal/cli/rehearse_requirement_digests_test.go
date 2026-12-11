package cli

import (
	"errors"
	"strings"
	"testing"
)

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:requirement-baseline-is-approval-record — requirement-digests passes the record and project on, exits 3 naming the links that do not resolve, and 2 for a record it cannot use
func TestRehearseRequirementDigests_ExitCodes(t *testing.T) {
	var gotFile, gotProject string
	swapRecord := func(unresolved []string, err error) {
		old := recordRequirementDigestsFn
		recordRequirementDigestsFn = func(file, project string) ([]string, error) {
			gotFile, gotProject = file, project
			return unresolved, err
		}
		t.Cleanup(func() { recordRequirementDigestsFn = old })
	}

	swapRecord(nil, nil)
	out, _, err := runRehearseCmd(t, "requirement-digests", "--project-path", "models", "models/formal-approvals.json")
	if err != nil || gotFile != "models/formal-approvals.json" || gotProject != "models" || !strings.Contains(out, "review the change and commit it") {
		t.Fatalf("ok: %v %q %q %q", err, gotFile, gotProject, out)
	}

	swapRecord([]string{"D https://x#req:a", "E https://x#req:b"}, nil)
	_, _, err = runRehearseCmd(t, "requirement-digests", "a.json")
	if rehearseExit(t, err) != 3 || !strings.Contains(err.Error(), "D https://x#req:a\n  E https://x#req:b") {
		t.Fatalf("unresolved: %v", err)
	}

	swapRecord(nil, errors.New("not an approval record"))
	_, _, err = runRehearseCmd(t, "requirement-digests", "a.json")
	if rehearseExit(t, err) != 2 || !strings.Contains(err.Error(), "not an approval record") {
		t.Fatalf("unusable record: %v", err)
	}

	if _, _, err := runRehearseCmd(t, "requirement-digests"); err == nil {
		t.Fatal("no record named was accepted")
	}
}
