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

func TestFormalizesIndexGroupsAndSorts(t *testing.T) {
	dir := t.TempDir()
	b := writeScanFile(t, dir, "B.lean", formalizesLine("feature/credits#req:z")+"\n"+formalizesLine("feature/credits#req:a")+"\n")
	a := writeScanFile(t, dir, "A.lean", "\n"+formalizesLine("feature/credits#req:a")+"\n"+formalizesLine("feature/credits#REQ:a")+"\n")
	result, err := ScanFiles([]string{b, a})
	if err != nil {
		t.Fatal(err)
	}
	entries := FormalizesIndex(result, nil)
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
	out := FormatFormalizesIndex(result, nil)
	wantOut := "formalizes:\n  spec/features/credits#req:a\n    " + a + ":2\n    " + a + ":3\n    " + b + ":2\n  spec/features/credits#req:z\n    " + b + ":1\n"
	if out != wantOut {
		t.Fatalf("FormatFormalizesIndex =\n%s\nwant\n%s", out, wantOut)
	}
}

// A tree with no formalizes directive gets no index, so its output is what it
// was before the relation existed (repo-config#req:formal-block-optional).
func TestFormalizesIndexEmptyWithoutLinks(t *testing.T) {
	dir := t.TempDir()
	path := writeScanFile(t, dir, "a.go", "// specscore:"+"implements feature/credits#req:x\n")
	result, err := ScanFiles([]string{path})
	if err != nil {
		t.Fatal(err)
	}
	if got := FormatFormalizesIndex(result, nil); got != "" {
		t.Fatalf("index = %q, want empty", got)
	}
	if len(FormalizesIndex(result, nil)) != 0 || len(result.Formalizes) != 0 {
		t.Fatal("no formalizes entries expected")
	}
}

// Prose that merely mentions the relation never turns a legacy citation into a
// formalizes directive or a malformed one (review finding 4).
func TestFormalizesRecognizedOnlyAfterCommentPrefix(t *testing.T) {
	legacy := "// specscore:feature/credits see specscore:" + "formalizes"
	d, err := ParseDirective(legacy)
	if err != nil || d.Relation != RelationReferences || d.Target.ResolvedPath != "spec/features/credits" {
		t.Fatalf("legacy line with trailing prose: %+v %v", d, err)
	}
	withTarget := "// specscore:feature/credits see specscore:" + "formalizes feature/other#req:x"
	// origin/main rejects this line as an unknown relation; it is not rewritten.
	if d, err = ParseDirective(withTarget); err == nil || !strings.Contains(err.Error(), "unknown source relation") {
		t.Fatalf("a mention followed by a target must parse as on origin/main: %+v %v", d, err)
	}
	for _, line := range []string{
		"/* specscore:" + "formalizes feature/credits#req:x */",
		"  # specscore:" + "formalizes feature/credits#req:x",
		"; specscore:" + "formalizes feature/credits#req:x",
	} {
		if d, err := ParseDirective(line); err != nil || d.Relation != RelationFormalizes {
			t.Fatalf("%q: %+v %v", line, d, err)
		}
	}
}

func TestFormalizesIndexKeyFunctionDecidesRows(t *testing.T) {
	dir := t.TempDir()
	a := writeScanFile(t, dir, "a.lean", formalizesLine("feature/credits#req:x")+"\n")
	b := writeScanFile(t, dir, "b.lean", formalizesLine("https://specscore.org/github.com/acme/orders/spec/features/credits#REQ:x")+"\n")
	result, err := ScanFiles([]string{a, b})
	if err != nil {
		t.Fatal(err)
	}
	// One key for both spellings: one row, labelled by its least spelling
	// whichever link is seen first.
	same := func(string, *Reference) string { return "one" }
	for i := 0; i < 20; i++ {
		entries := FormalizesIndex(result, same)
		if len(entries) != 1 || len(entries[0].Locations) != 2 || entries[0].Display != "spec/features/credits#req:x" {
			t.Fatalf("one key must give one row: %+v", entries)
		}
	}
	// Two keys for one spelling (two nested projects): two rows with the same
	// label, in key order.
	byFile := func(file string, _ *Reference) string { return filepath.Base(file) }
	short := writeScanFile(t, dir, "c.lean", formalizesLine("feature/credits#req:x")+"\n")
	result, err = ScanFiles([]string{short, a})
	if err != nil {
		t.Fatal(err)
	}
	entries := FormalizesIndex(result, byFile)
	if len(entries) != 2 || entries[0].Display != entries[1].Display || entries[0].Target != "a.lean" || entries[1].Target != "c.lean" {
		t.Fatalf("rows = %+v", entries)
	}
}

func TestParseDirectiveFormalizesRejectsUnparsableTarget(t *testing.T) {
	if _, err := ParseDirective(formalizesLine("specscore://")); err == nil {
		t.Fatal("a formalizes target that is not a reference must be rejected")
	}
}

func TestLocalResolverTargetKey(t *testing.T) {
	root := t.TempDir()
	writeResolverConfig(t, root, "github.com", "acme", "orders")
	writeResolverFeature(t, root, "credits", "#### REQ: x\n")
	resolver := NewLocalResolver(filepath.Join(root, "spec"))
	key := func(raw string) string {
		t.Helper()
		ref, err := ParseReference(raw)
		if err != nil {
			t.Fatal(err)
		}
		return resolver.TargetKey(ref)
	}
	short := key("specscore:feature/credits#req:x")
	url := key("https://specscore.org/github.com/acme/orders/spec/features/credits#REQ:x")
	if short != url || !strings.HasSuffix(short, "/spec/features/credits#req:x") {
		t.Fatalf("one REQ, two spellings: %q vs %q", short, url)
	}
	if other := key("specscore:feature/credits#req:y"); other == short {
		t.Fatalf("different REQs must have different keys: %q", other)
	}
	// An unresolvable citation is keyed by its canonical spelling: an
	// unconfigured repository, a path into a directory that is no project.
	if got := key("https://specscore.org/github.com/other/repo/spec/features/credits#req:x"); !strings.Contains(got, "github.com/other/repo") {
		t.Fatalf("unavailable repository key = %q", got)
	}
	if got := key("https://specscore.org/github.com/acme/orders/nowhere/spec/features/credits#req:x"); !strings.Contains(got, "nowhere") {
		t.Fatalf("path with no project key = %q", got)
	}
	// A configured local mirror is keyed by its own directory.
	mirror := t.TempDir()
	writeResolverConfig(t, mirror, "github.com", "acme", "mirror")
	writeResolverFeature(t, mirror, "credits", "#### REQ: x\n")
	writeResolverConfig(t, root, "github.com", "acme", "orders", mirror)
	resolver = NewLocalResolver(filepath.Join(root, "spec"))
	if got := key("https://specscore.org/github.com/acme/mirror/spec/features/credits#req:x"); !strings.HasPrefix(got, filepath.ToSlash(mirror)) {
		t.Fatalf("mirror key = %q, want it under %q", got, mirror)
	}
}

// A line is never rewritten: formalizes past the first token parses exactly as
// origin/main parsed it (review round 6).
func TestFormalizesPastFirstTokenIsNotRewritten(t *testing.T) {
	url := "https://specscore.org/github.com/acme/orders/spec/features/credits"
	d, err := ParseDirective("// specscore:references " + url + "#section-specscore:" + "formalizes-guide")
	if err != nil || d.Relation != RelationReferences || d.Target.Fragment != "section-specscore:formalizes-guide" {
		t.Fatalf("fragment rewritten: %+v %v", d, err)
	}
	for _, line := range []string{
		"// " + url + "#req:x see specscore:" + "formalizes feature/other#req:y",
		"-- specscore:feature/credits#req:x see specscore:" + "formalizes feature/other#req:y",
	} {
		if d, err := ParseDirective(line); err == nil && d != nil && d.Relation == RelationFormalizes {
			t.Fatalf("%q became a formalizes directive", line)
		}
	}
	if _, err := ParseDirective("// see specscore:" + "formalizes feature/other#req:y"); err == nil {
		t.Fatal("origin/main reports an unknown relation for this line")
	}
}

func TestLocalResolverTargetKeyKeepsRevisionPins(t *testing.T) {
	root := t.TempDir()
	writeResolverConfig(t, root, "github.com", "acme", "orders")
	writeResolverFeature(t, root, "credits", "#### REQ: x\n")
	resolver := NewLocalResolver(filepath.Join(root, "spec"))
	key := func(raw string) string {
		ref, err := ParseReference(raw)
		if err != nil {
			t.Fatal(err)
		}
		return resolver.TargetKey(ref)
	}
	base := "https://specscore.org/github.com/acme/orders/spec/features/credits#req:x"
	plain, a, b := key(base), key(strings.Replace(base, "#", "?ref=aaaa#", 1)), key(strings.Replace(base, "#", "?ref=bbbb#", 1))
	if plain == a || a == b || plain == b {
		t.Fatalf("pinned and unpinned citations, and two pins, are three targets: %q %q %q", plain, a, b)
	}
}

func TestExtractReferenceURLNotAtLineStart(t *testing.T) {
	url := "https://specscore.org/github.com/acme/orders/spec/features/credits"
	if got := ExtractReference("see " + url + " and more"); got != url {
		t.Fatalf("URL inside a line = %q", got)
	}
	if got := ExtractReference("see " + url); got != url {
		t.Fatalf("URL at line end = %q", got)
	}
	if got := ExtractReference("// " + url); got != url {
		t.Fatalf("URL after a comment prefix at line end = %q", got)
	}
}

// A pinned anchor and an unpinned anchor whose fragment spells a pin are two
// targets.
func TestLocalResolverTargetKeyPinCannotBeForgedByFragment(t *testing.T) {
	root := t.TempDir()
	writeResolverConfig(t, root, "github.com", "acme", "orders")
	writeResolverFeature(t, root, "credits", "#### REQ: x\n")
	resolver := NewLocalResolver(filepath.Join(root, "spec"))
	pinned, _ := ParseReference("specscore:feature/credits?ref=aaaa#req:x")
	forged, _ := ParseReference("specscore:feature/credits#req:x%3Fref=aaaa")
	if resolver.TargetKey(pinned) == resolver.TargetKey(forged) {
		t.Fatal("a fragment must not be able to spell a revision pin")
	}
}

// A line with no formalizes in it parses as it does on origin/main: the first
// `specscore:` token wins over a leading URL (review round 5).
func TestLegacyExtractionKeepsOriginMainPrecedence(t *testing.T) {
	line := "// https://specscore.org/github.com/acme/orders/spec/features/missing#req:x see specscore:feature/credits#req:x"
	d, err := ParseDirective(line)
	if err != nil || d.Relation != RelationReferences || !strings.HasSuffix(d.Target.ResolvedPath, "spec/features/credits") {
		t.Fatalf("the short citation is the target: %+v %v", d, err)
	}
	if got := ExtractReference(line); got != "specscore:feature/credits#req:x" {
		t.Fatalf("ExtractReference = %q", got)
	}
}

// A sparse mirror whose formal projects are not checked out is still a mirror:
// identity lookup never reads the formal block (review round 7).
func TestMirrorIdentityIgnoresFormalBlock(t *testing.T) {
	root := t.TempDir()
	mirror := t.TempDir()
	writeResolverConfig(t, mirror, "github.com", "acme", "mirror")
	cfgPath := filepath.Join(mirror, "specscore.yaml")
	body, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, append(body, []byte("formal:\n  lean4:\n    projects: [proofs]\n    x-build-matrix:\n      ? [linux, amd64]\n      : release\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	writeResolverFeature(t, mirror, "credits", "#### REQ: x\n")
	writeResolverConfig(t, root, "github.com", "acme", "orders", mirror)
	resolver := NewLocalResolver(filepath.Join(root, "spec"))
	ref, err := ParseReference("https://specscore.org/github.com/acme/mirror/spec/features/credits#req:x")
	if err != nil {
		t.Fatal(err)
	}
	if got := resolver.TargetKey(ref); !strings.HasPrefix(got, filepath.ToSlash(mirror)) {
		t.Fatalf("mirror key = %q, want it under %q", got, mirror)
	}
}
