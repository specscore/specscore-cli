package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
)

// The golden files under testdata/rehearse-no-formal-golden were captured from
// the specscore binary built at 7997615a, before formal evidence existed,
// running the scenarios in testdata/rehearse-no-formal with PATH=/usr/bin:/bin
// (no lake). Only durations are normalized.
var durationRE = regexp.MustCompile(`("duration_ms": )\d+|(  )\d+(ms\n)`)

func normalizeDurations(s string) string {
	return durationRE.ReplaceAllString(s, "${1}${2}0${3}")
}

func readGolden(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:no-formal-runs-as-before — a project with no formal scenarios, on a machine with no lake, gives byte-identical human, JSON and filtered output and the same exit codes as the binary built before formal evidence existed
func TestRehearseRun_NoFormalProjectRunsExactlyAsBefore(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join("testdata", "rehearse-no-formal")
	entries, err := os.ReadDir(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(src, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, e.Name()), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	goldenDir, err := filepath.Abs(filepath.Join("testdata", "rehearse-no-formal-golden"))
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	t.Setenv("PATH", "/usr/bin:/bin")
	files := []string{"pass.md", "fail.md", "needs-lake.md", "no-steps.md"}

	exits := map[string]string{}
	for _, c := range []struct {
		name  string
		extra []string
	}{
		{"human", nil},
		{"json", []string{"--format", "json"}},
		{"filter", []string{"--filter", "demo#ac:pass"}},
	} {
		args := append(append([]string{"run"}, c.extra...), files...)
		out, _, err := runRehearseCmd(t, args...)
		if got, want := normalizeDurations(out), readGolden(t, goldenDir, c.name+".golden"); got != want {
			t.Errorf("%s output differs from the pre-formal binary:\n--- got\n%s\n--- want\n%s", c.name, got, want)
		}
		if err == nil {
			exits[c.name] = "0"
		} else {
			exits[c.name] = strconv.Itoa(rehearseExit(t, err)) + " " + err.Error()
		}
	}
	got := "human " + exits["human"] + "\njson " + exits["json"] + "\nfilter " + exits["filter"] + "\n"
	if want := readGolden(t, goldenDir, "exit.golden"); got != want {
		t.Errorf("exit codes differ from the pre-formal binary:\n--- got\n%s--- want\n%s", got, want)
	}
}
