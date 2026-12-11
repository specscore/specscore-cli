package sourceref

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// formalizesLine builds a Lean comment line by concatenation, so this test file
// carries no line the dogfood check would read as a real citation.
func formalizesLine(target string) string {
	return "-- specscore:" + "formalizes " + target
}

// specscore:verifies https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/code/deps#ac:formalizes-links-checked-and-indexed
func TestParseDirectiveFormalizes(t *testing.T) {
	for _, line := range []string{
		formalizesLine("feature/credits#req:no-overdraft"),
		"  " + formalizesLine("https://specscore.org/github.com/acme/orders/spec/features/credits#REQ:no-overdraft"),
	} {
		d, err := ParseDirective(line)
		if err != nil {
			t.Fatalf("%q: %v", line, err)
		}
		if d.Relation != RelationFormalizes {
			t.Fatalf("%q relation = %q", line, d.Relation)
		}
		if err := ValidateDirective(d); err != nil {
			t.Fatalf("%q: %v", line, err)
		}
	}
	d, err := ParseDirective(formalizesLine("feature/credits#ac:total"))
	if err != nil || ValidateDirective(d) != nil {
		t.Fatalf("a formalizes link to an AC is valid: %v %v", err, ValidateDirective(d))
	}
	if got := d.Canonical(); got != "specscore:formalizes specscore:spec/features/credits#ac:total" {
		t.Fatalf("Canonical() = %q", got)
	}
	if _, err := ParseDirective("-- specscore:" + "formalizes"); err == nil || !strings.Contains(err.Error(), "malformed") {
		t.Fatalf("a formalizes directive with no target is malformed: %v", err)
	}
}

// specscore:verifies https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/code/deps#ac:formalizes-links-checked-and-indexed
func TestValidateFormalizesTargets(t *testing.T) {
	for _, raw := range []string{"feature/credits", "feature/credits#other", "plan/credits#req:x", "doc/credits"} {
		d, err := ParseDirective(formalizesLine(raw))
		if err != nil {
			t.Fatalf("%q: %v", raw, err)
		}
		if err := ValidateDirective(d); err == nil || !strings.Contains(err.Error(), "formalizes target must be a REQ or an AC") {
			t.Fatalf("%q must be rejected as a formalizes target: %v", raw, err)
		}
	}
}

func writeScanFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// specscore:verifies https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/code/deps#ac:formalizes-links-checked-and-indexed
func TestScanFilesRecordsEveryFormalizesLine(t *testing.T) {
	dir := t.TempDir()
	lean := writeScanFile(t, dir, "Properties.lean", strings.Join([]string{
		"/-- Paid credits go first.",
		formalizesLine("feature/credits#req:paid-first"),
		"-/",
		"theorem a : True := trivial",
		"/-- Same requirement, a second proposition.",
		formalizesLine("feature/credits#req:paid-first"),
		formalizesLine("feature/credits#ac:total"),
		"-/",
		"theorem b : True := trivial",
		"/-- A target that is not a REQ or an AC.",
		formalizesLine("feature/credits"),
		"-/",
	}, "\n")+"\n")
	md := writeScanFile(t, dir, "notes.md", "text\n\n"+formalizesLine("feature/credits#req:other")+"\n")
	plain := writeScanFile(t, dir, "plain.go", "package p\n")

	result, err := ScanFiles([]string{lean, md, plain})
	if err != nil {
		t.Fatal(err)
	}
	got := result.Formalizes[lean]
	if len(got) != 3 || got[0].Line != 2 || got[1].Line != 6 || got[2].Line != 7 {
		t.Fatalf("both lines linking the same REQ must be kept with their line numbers: %+v", got)
	}
	if len(result.Formalizes[md]) != 1 || result.Formalizes[md][0].Line != 3 {
		t.Fatalf("the Markdown directive is recorded: %+v", result.Formalizes[md])
	}
	if _, ok := result.Formalizes[plain]; ok {
		t.Fatal("a file with no formalizes line has no entry")
	}
	if errs := result.ParseErrors[lean]; len(errs) != 1 || errs[0].Line != 11 || !strings.Contains(errs[0].Err.Error(), "formalizes target must be a REQ or an AC") {
		t.Fatalf("the invalid target is a parse error on its line, not a link: %+v", errs)
	}
}

// specscore:verifies https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/code/deps#ac:formalizes-links-checked-and-indexed
func TestFormalizesIndexGroupsAndSorts(t *testing.T) {
	dir := t.TempDir()
	b := writeScanFile(t, dir, "B.lean", formalizesLine("feature/credits#req:z")+"\n"+formalizesLine("feature/credits#req:a")+"\n")
	a := writeScanFile(t, dir, "A.lean", "\n"+formalizesLine("feature/credits#req:a")+"\n"+formalizesLine("feature/credits#REQ:a")+"\n")
	result, err := ScanFiles([]string{b, a})
	if err != nil {
		t.Fatal(err)
	}
	entries := FormalizesIndex(result)
	if len(entries) != 2 {
		t.Fatalf("entries = %+v", entries)
	}
	first := entries[0]
	if first.Display != "spec/features/credits#req:a" || len(first.Locations) != 3 {
		t.Fatalf("first entry = %+v", first)
	}
	want := []FormalizesLocation{{a, 2}, {a, 3}, {b, 2}}
	for i, loc := range want {
		if first.Locations[i] != loc {
			t.Fatalf("location %d = %+v, want %+v", i, first.Locations[i], loc)
		}
	}
	out := FormatFormalizesIndex(result)
	wantOut := "formalizes:\n  spec/features/credits#req:a\n    " + a + ":2\n    " + a + ":3\n    " + b + ":2\n  spec/features/credits#req:z\n    " + b + ":1\n"
	if out != wantOut {
		t.Fatalf("FormatFormalizesIndex =\n%s\nwant\n%s", out, wantOut)
	}
}

// A tree with no formalizes directive gets no index, so its output is what it
// was before the relation existed (repo-config#req:formal-block-optional).
// specscore:verifies https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/code/deps#ac:formalizes-links-checked-and-indexed
func TestFormalizesIndexEmptyWithoutLinks(t *testing.T) {
	dir := t.TempDir()
	path := writeScanFile(t, dir, "a.go", "// specscore:"+"implements feature/credits#req:x\n")
	result, err := ScanFiles([]string{path})
	if err != nil {
		t.Fatal(err)
	}
	if got := FormatFormalizesIndex(result); got != "" {
		t.Fatalf("index = %q, want empty", got)
	}
	if len(FormalizesIndex(result)) != 0 || len(result.Formalizes) != 0 {
		t.Fatal("no formalizes entries expected")
	}
}
