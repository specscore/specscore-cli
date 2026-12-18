package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/specscore/specscore-cli/pkg/exitcode"
	"github.com/specscore/specscore-cli/pkg/rule"
	"github.com/spf13/cobra"
)

// runRule executes `specscore rule <args...>` against the given project root,
// returning stdout, stderr, and the error (which carries the exit code).
func runRule(t *testing.T, root string, args ...string) (string, string, error) {
	t.Helper()
	cmd := ruleCommand()
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs(append(args, "--project", root))
	err := cmd.Execute()
	return out.String(), errOut.String(), err
}

func setupRuleProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "spec", "features"), 0o755); err != nil {
		t.Fatal(err)
	}
	return root
}

func readRuleIndex(t *testing.T, root string) string {
	t.Helper()
	b, err := os.ReadFile(rule.IndexPath(rule.RulesDir(root)))
	if err != nil {
		t.Fatalf("reading the rules index: %v", err)
	}
	return string(b)
}

func readRuleDetail(t *testing.T, root, slug string) string {
	t.Helper()
	b, err := os.ReadFile(rule.DetailPath(rule.RulesDir(root), slug))
	if err != nil {
		t.Fatalf("reading rule detail %s: %v", slug, err)
	}
	return string(b)
}

// writeCanonicalLesson materializes a canonical Lesson so promotion and
// reciprocity paths have something real to link against.
func writeCanonicalLesson(t *testing.T, root, slug, control string) string {
	t.Helper()
	dir := filepath.Join(root, "spec", "lessons", slug)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := "---\nformat: https://specscore.org/lesson-specification\nstatus: Recorded\n---\n\n" +
		"# Lesson: " + rule.TitleCaseFromSlug(slug) + "\n\n" +
		"**Status:** Recorded\n**Date:** 2026-09-03\n**Owner:** alex\n" +
		"**Classifications:** process\n**Legacy Provenance:** —\n**Duplicate Of:** —\n" +
		"**Supersedes:** —\n**Superseded By:** —\n\n" +
		"## Lesson\n\nThe durable rule.\n\n## Enforcement\n\n**Control:** " + control +
		"\n**Verification:** CI runs the conformance suite.\n**Evidence:** —\n\n" +
		"## Open Questions\n\nNone at this time.\n"
	path := filepath.Join(dir, "README.md")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// writeRuleDecision materializes a Decision so a rule may cite it: typed source
// references are resolved at write time now, not merely parsed.
func writeRuleDecision(t *testing.T, root, stem string) {
	t.Helper()
	dir := filepath.Join(root, "spec", "decisions")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, stem+".md"), []byte("# Decision: X\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeRuleSkillFile(t *testing.T, root, name, body string) {
	t.Helper()
	dir := filepath.Join(root, rule.DefaultSkillsPath, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// ----- group wiring -----

func TestRuleGroupPrintsHelp(t *testing.T) {
	cmd := ruleCommand()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(nil)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("rule group: %v", err)
	}
	for _, want := range []string{"new", "expand", "list", "show", "update", "delete", "promote", "lint"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("group help missing subcommand %q:\n%s", want, out.String())
		}
	}
}

// The singular `rule` group and the plural `rules` lint catalog are different
// commands; registering one must never shadow the other.
func TestRuleAndRulesAreDistinctCommands(t *testing.T) {
	root, _ := newRootCommand()
	var singular, plural bool
	for _, c := range root.Commands() {
		switch c.Name() {
		case "rule":
			singular = true
		case "rules":
			plural = true
		}
	}
	if !singular || !plural {
		t.Fatalf("expected both `rule` and `rules`; got singular=%v plural=%v", singular, plural)
	}
}

// Every rule verb must accept --format json, which is what makes the group
// usable from an agent rather than only from a terminal.
func TestEveryRuleVerbAcceptsFormatJSON(t *testing.T) {
	for _, sub := range ruleCommand().Commands() {
		if sub.Flags().Lookup("format") == nil {
			t.Errorf("`rule %s` has no --format flag", sub.Name())
		}
	}
}

// ----- new -----

// AC: an unflagged `rule new` records an inline rule: one index row, no
// directory. That is the friction argument the kind rests on.
func TestRuleNewIsInlineByDefault(t *testing.T) {
	root := setupRuleProject(t)
	out, _, err := runRule(t, root, "new", "never-mock-backends",
		"--statement", "Never ship a mocked extension backend.")
	if err != nil {
		t.Fatalf("rule new: %v", err)
	}
	if !strings.Contains(out, filepath.Join("rules", "README.md")) {
		t.Fatalf("an inline rule must point the caller at the index, got %q", out)
	}
	index := readRuleIndex(t, root)
	if !strings.Contains(index, "| never-mock-backends | Draft | fleet | Stated | — | — | Never ship a mocked extension backend. |") {
		t.Fatalf("row not recorded:\n%s", index)
	}
	if strings.Contains(index, "[never-mock-backends]") {
		t.Fatalf("an inline rule must not be linked:\n%s", index)
	}
	if _, err := os.Stat(filepath.Join(rule.RulesDir(root), "never-mock-backends")); !os.IsNotExist(err) {
		t.Fatal("an inline rule must not create a directory")
	}
	// The ancestor index is materialized too, so a fresh project is usable.
	if _, err := os.Stat(filepath.Join(root, "spec", "README.md")); err != nil {
		t.Fatalf("spec/README.md not materialized: %v", err)
	}
	if _, _, err := runRule(t, root, "lint"); err != nil {
		t.Fatalf("rule lint after new: %v", err)
	}
}

func TestRuleNewWithOnlyASlugIsLintClean(t *testing.T) {
	root := setupRuleProject(t)
	if _, _, err := runRule(t, root, "new", "x"); err != nil {
		t.Fatalf("rule new: %v", err)
	}
	if _, _, err := runRule(t, root, "lint"); err != nil {
		t.Fatalf("a slug-only rule is not lint-clean: %v", err)
	}
}

func TestRuleNewDetailed(t *testing.T) {
	root := setupRuleProject(t)
	out, _, err := runRule(t, root, "new", "gofmt-first",
		"--title", "Format Go First",
		"--statement", "Always run gofmt on changed Go files before any build.",
		"--scope", "fleet", "--scope", "path:**/*.go",
		"--enforcement", "Enforced", "--control", "wb pre-commit hook",
		"--status", "Active", "--owner", "alex", "--date", "2026-09-03",
		"--detailed", "--format", "json")
	if err != nil {
		t.Fatalf("rule new --detailed: %v", err)
	}
	var result ruleWriteResult
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, out)
	}
	if result.Slug != "gofmt-first" || result.Form != "detailed" || !result.Detailed || result.Status != "Active" {
		t.Fatalf("result = %+v", result)
	}
	index := readRuleIndex(t, root)
	if !strings.Contains(index, "[gofmt-first](gofmt-first/README.md)") {
		t.Fatalf("a detailed rule's row must link to its document:\n%s", index)
	}
	body := readRuleDetail(t, root, "gofmt-first")
	for _, want := range []string{
		"status: Active", "# Rule: Format Go First",
		"**Scope:** fleet, path:**/*.go", "**Enforcement:** Enforced", "**Control:** wb pre-commit hook",
		"## Instructions", "### Compliant", "### Violation",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("detail document missing %q:\n%s", want, body)
		}
	}
	if _, _, err := runRule(t, root, "lint"); err != nil {
		t.Fatalf("a detailed rule is not lint-clean: %v", err)
	}
}

// A document-only flag has nowhere to live on an inline rule, so passing one
// implies --detailed rather than being silently dropped.
func TestRuleNewDetailFlagsImplyDetailed(t *testing.T) {
	for _, flag := range []string{"--why", "--exceptions", "--instructions", "--compliant", "--violation", "--supersedes", "--trigger"} {
		t.Run(flag, func(t *testing.T) {
			root := setupRuleProject(t)
			if _, _, err := runRule(t, root, "new", "x", flag, "some-value"); err != nil {
				t.Fatalf("rule new %s: %v", flag, err)
			}
			if _, err := os.Stat(rule.DetailPath(rule.RulesDir(root), "x")); err != nil {
				t.Fatalf("%s did not imply --detailed: %v", flag, err)
			}
		})
	}
	t.Run("--skill", func(t *testing.T) {
		root := setupRuleProject(t)
		if _, _, err := runRule(t, root, "new", "x", "--skill", "go-hygiene"); err != nil {
			t.Fatalf("rule new --skill: %v", err)
		}
		body := readRuleDetail(t, root, "x")
		if !strings.Contains(body, "skill:go-hygiene") {
			t.Fatalf("skill reference not recorded:\n%s", body)
		}
	})
}

// TestRuleNewTriggerWritesTheHeaderLine covers item 2 of the progressive-
// discovery brief: --trigger on `rule new` writes **Trigger:** into the
// detail document header, and a value over the 90-character limit is
// refused before anything is written.
func TestRuleNewTriggerWritesTheHeaderLine(t *testing.T) {
	root := setupRuleProject(t)
	if _, _, err := runRule(t, root, "new", "always-qualify-version-numbers", "--detailed",
		"--statement", "Always qualify a version number with what it belongs to.",
		"--trigger", "about to write v2 without saying what it belongs to"); err != nil {
		t.Fatalf("rule new --trigger: %v", err)
	}
	body := readRuleDetail(t, root, "always-qualify-version-numbers")
	if !strings.Contains(body, "**Trigger:** about to write v2 without saying what it belongs to") {
		t.Fatalf("Trigger header line not written:\n%s", body)
	}
	if _, _, err := runRule(t, root, "lint"); err != nil {
		t.Fatalf("a rule with a short Trigger must stay lint-clean: %v", err)
	}
}

func TestRuleNewTriggerOverTheLimitIsRefused(t *testing.T) {
	root := setupRuleProject(t)
	over90 := strings.Repeat("a", 91)
	_, _, err := runRule(t, root, "new", "x", "--trigger", over90)
	if got := exitCodeOf(err); got != exitcode.InvalidArgs {
		t.Fatalf("exit = %d, want %d (err=%v)", got, exitcode.InvalidArgs, err)
	}
	if _, err := os.Stat(rule.DetailPath(rule.RulesDir(root), "x")); !os.IsNotExist(err) {
		t.Fatal("a rejected --trigger must not write the document")
	}
	// Normalize fails before the index is even ensured, so nothing — not even
	// the ancestor indexes — is written.
	if _, err := os.Stat(rule.IndexPath(rule.RulesDir(root))); !os.IsNotExist(err) {
		t.Fatal("a rejected --trigger must not write the rules index either")
	}
}

func TestRuleNewRejects(t *testing.T) {
	root := setupRuleProject(t)
	if _, _, err := runRule(t, root, "new", "ok-rule"); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name     string
		args     []string
		wantCode int
	}{
		{name: "missing slug", args: []string{"new"}, wantCode: exitcode.InvalidArgs},
		{name: "two slugs", args: []string{"new", "a", "b"}, wantCode: exitcode.InvalidArgs},
		{name: "invalid slug", args: []string{"new", "Not A Slug"}, wantCode: exitcode.InvalidArgs},
		{name: "invalid format", args: []string{"new", "x", "--format", "toml"}, wantCode: exitcode.InvalidArgs},
		{name: "invalid scope", args: []string{"new", "x", "--scope", "team:platform"}, wantCode: exitcode.InvalidArgs},
		{name: "invalid source", args: []string{"new", "x", "--source", "bogus"}, wantCode: exitcode.InvalidArgs},
		{name: "invalid status", args: []string{"new", "x", "--status", "Pending"}, wantCode: exitcode.InvalidArgs},
		{name: "invalid skill", args: []string{"new", "x", "--skill", "Not A Skill"}, wantCode: exitcode.InvalidArgs},
		{name: "enforced without control", args: []string{"new", "x", "--enforcement", "Enforced"}, wantCode: exitcode.InvalidArgs},
		{name: "existing slug", args: []string{"new", "ok-rule"}, wantCode: exitcode.Conflict},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := runRule(t, root, tc.args...)
			if got := exitCodeOf(err); got != tc.wantCode {
				t.Fatalf("exit = %d, want %d (err=%v)", got, tc.wantCode, err)
			}
		})
	}
}

func TestRuleNewForceOverwrites(t *testing.T) {
	root := setupRuleProject(t)
	if _, _, err := runRule(t, root, "new", "x", "--statement", "First.", "--detailed"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runRule(t, root, "new", "x", "--statement", "Second.", "--detailed", "--force"); err != nil {
		t.Fatalf("rule new --force: %v", err)
	}
	if !strings.Contains(readRuleDetail(t, root, "x"), "**Statement:** Second.") {
		t.Fatal("--force did not overwrite the document")
	}
	if strings.Count(readRuleIndex(t, root), "| [x](x/README.md) |") != 1 {
		t.Fatalf("index row duplicated:\n%s", readRuleIndex(t, root))
	}
}

// ----- expand -----

func TestRuleExpand(t *testing.T) {
	root := setupRuleProject(t)
	if _, _, err := runRule(t, root, "new", "x",
		"--statement", "Always x.", "--scope", "path:**/*.go",
		"--enforcement", "Enforced", "--control", "wb hook", "--status", "Active"); err != nil {
		t.Fatal(err)
	}
	out, _, err := runRule(t, root, "expand", "x", "--why", "Because it matters.", "--format", "json")
	if err != nil {
		t.Fatalf("rule expand: %v", err)
	}
	var result ruleWriteResult
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, out)
	}
	if result.Action != "expanded" || result.Form != "detailed" {
		t.Fatalf("result = %+v", result)
	}
	// Everything the row already said is carried over verbatim, so the new
	// document starts in agreement with it.
	body := readRuleDetail(t, root, "x")
	for _, want := range []string{
		"**Status:** Active", "**Statement:** Always x.", "**Scope:** path:**/*.go",
		"**Enforcement:** Enforced", "**Control:** wb hook", "**Why:** Because it matters.",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("expanded document missing %q:\n%s", want, body)
		}
	}
	if !strings.Contains(readRuleIndex(t, root), "[x](x/README.md)") {
		t.Fatalf("expand did not link the row:\n%s", readRuleIndex(t, root))
	}
	if _, _, err := runRule(t, root, "lint"); err != nil {
		t.Fatalf("expanded rule is not lint-clean: %v", err)
	}
}

func TestRuleExpandRejects(t *testing.T) {
	root := setupRuleProject(t)
	if _, _, err := runRule(t, root, "new", "detailed-already", "--detailed"); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name     string
		args     []string
		wantCode int
	}{
		{name: "missing slug", args: []string{"expand"}, wantCode: exitcode.InvalidArgs},
		{name: "two slugs", args: []string{"expand", "a", "b"}, wantCode: exitcode.InvalidArgs},
		{name: "bad format", args: []string{"expand", "detailed-already", "--format", "toml"}, wantCode: exitcode.InvalidArgs},
		{name: "unknown rule", args: []string{"expand", "ghost"}, wantCode: exitcode.NotFound},
		{name: "already detailed", args: []string{"expand", "detailed-already"}, wantCode: exitcode.Conflict},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := runRule(t, root, tc.args...)
			if got := exitCodeOf(err); got != tc.wantCode {
				t.Fatalf("exit = %d, want %d (err=%v)", got, tc.wantCode, err)
			}
		})
	}
}

// ----- list -----

func TestRuleList(t *testing.T) {
	root := setupRuleProject(t)
	if _, _, err := runRule(t, root, "new", "zeta", "--statement", "Never zeta.", "--scope", "path:**/*.go",
		"--enforcement", "Enforced", "--control", "wb hook", "--status", "Active", "--detailed"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runRule(t, root, "new", "alpha", "--statement", "Always alpha.", "--scope", "fleet"); err != nil {
		t.Fatal(err)
	}

	t.Run("sorted by slug", func(t *testing.T) {
		out, _, err := runRule(t, root, "list")
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSpace(out), "\n")
		if len(lines) != 2 || !strings.HasPrefix(lines[0], "alpha\t") || !strings.HasPrefix(lines[1], "zeta\t") {
			t.Fatalf("listing = %q", out)
		}
	})

	t.Run("json carries the row and its form", func(t *testing.T) {
		out, _, err := runRule(t, root, "list", "--format", "json")
		if err != nil {
			t.Fatal(err)
		}
		var entries []ruleListEntry
		if err := json.Unmarshal([]byte(out), &entries); err != nil {
			t.Fatalf("stdout is not JSON: %v\n%s", err, out)
		}
		if len(entries) != 2 || entries[0].Slug != "alpha" || entries[0].Detailed {
			t.Fatalf("entries = %+v", entries)
		}
		if !entries[1].Detailed || entries[1].Enforcement != "Enforced" {
			t.Fatalf("entries = %+v", entries)
		}
		// Absent lists render as [] rather than null, so a consumer can index
		// them without a nil check.
		if entries[0].Sources == nil || entries[0].Scope == nil {
			t.Fatalf("nil slices in JSON output: %+v", entries[0])
		}
	})

	t.Run("yaml", func(t *testing.T) {
		out, _, err := runRule(t, root, "list", "--format", "yaml")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, "slug: alpha") {
			t.Fatalf("yaml listing = %q", out)
		}
	})

	t.Run("filters", func(t *testing.T) {
		cases := []struct {
			name string
			args []string
			want []string
		}{
			{name: "status", args: []string{"list", "--status", "active"}, want: []string{"zeta"}},
			{name: "enforcement", args: []string{"list", "--enforcement", "stated"}, want: []string{"alpha"}},
			{name: "scope exact", args: []string{"list", "--scope", "path:**/*.go"}, want: []string{"zeta"}},
			{name: "applies-to go file", args: []string{"list", "--applies-to", "internal/cli/x.go"}, want: []string{"alpha", "zeta"}},
			{name: "applies-to md file", args: []string{"list", "--applies-to", "docs/x.md"}, want: []string{"alpha"}},
			{name: "composed filters", args: []string{"list", "--applies-to", "internal/cli/x.go", "--status", "Active"}, want: []string{"zeta"}},
			{name: "no match is empty", args: []string{"list", "--status", "Superseded"}, want: nil},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				out, _, err := runRule(t, root, tc.args...)
				if err != nil {
					t.Fatalf("list: %v", err)
				}
				var got []string
				for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
					if line != "" {
						got = append(got, strings.SplitN(line, "\t", 2)[0])
					}
				}
				if strings.Join(got, ",") != strings.Join(tc.want, ",") {
					t.Fatalf("list = %v, want %v", got, tc.want)
				}
			})
		}
	})

	t.Run("rejects unknown filter values", func(t *testing.T) {
		for _, args := range [][]string{
			{"list", "--status", "bogus"},
			{"list", "--enforcement", "bogus"},
			{"list", "--scope", "team:platform"},
			{"list", "--format", "toml"},
		} {
			_, _, err := runRule(t, root, args...)
			if got := exitCodeOf(err); got != exitcode.InvalidArgs {
				t.Errorf("%v exit = %d, want %d", args, got, exitcode.InvalidArgs)
			}
		}
	})
}

func TestRuleListEmptyProject(t *testing.T) {
	root := setupRuleProject(t)
	out, _, err := runRule(t, root, "list")
	if err != nil {
		t.Fatalf("list on an empty project must exit 0: %v", err)
	}
	if strings.TrimSpace(out) != "" {
		t.Fatalf("stdout = %q, want empty", out)
	}
	out, _, err = runRule(t, root, "list", "--format", "json")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out) != "[]" {
		t.Fatalf("json listing = %q, want []", out)
	}
}

// ----- show -----

func TestRuleShow(t *testing.T) {
	root := setupRuleProject(t)
	writeCanonicalLesson(t, root, "kinder-fake", "Assert against the real adapter.")
	if _, _, err := runRule(t, root, "promote", "--from-lesson", "kinder-fake", "no-fakes"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runRule(t, root, "new", "inline-one", "--statement", "Always inline."); err != nil {
		t.Fatal(err)
	}

	t.Run("json resolves links for a detailed rule", func(t *testing.T) {
		out, _, err := runRule(t, root, "show", "no-fakes", "--format", "json")
		if err != nil {
			t.Fatal(err)
		}
		var doc ruleShowDoc
		if err := json.Unmarshal([]byte(out), &doc); err != nil {
			t.Fatalf("stdout is not JSON: %v\n%s", err, out)
		}
		if doc.Slug != "no-fakes" || doc.Form != "detailed" || doc.DetailPath == "" {
			t.Fatalf("doc = %+v", doc)
		}
		if len(doc.PromotingLessons) != 1 || doc.PromotingLessons[0] != "kinder-fake" {
			t.Fatalf("promoting lessons = %v", doc.PromotingLessons)
		}
		if len(doc.Sources) != 1 || doc.Sources[0] != "lesson:kinder-fake" {
			t.Fatalf("sources = %v", doc.Sources)
		}
		if len(doc.UnresolvedLinks) != 0 {
			t.Fatalf("unresolved = %v", doc.UnresolvedLinks)
		}
	})

	t.Run("json for an inline rule carries no document fields", func(t *testing.T) {
		out, _, err := runRule(t, root, "show", "inline-one", "--format", "json")
		if err != nil {
			t.Fatal(err)
		}
		var doc ruleShowDoc
		if err := json.Unmarshal([]byte(out), &doc); err != nil {
			t.Fatal(err)
		}
		if doc.Form != "inline" || doc.DetailPath != "" || doc.Why != "" {
			t.Fatalf("an inline rule must report no document fields: %+v", doc)
		}
		if doc.Skills == nil || doc.Scope == nil {
			t.Fatalf("nil slices in JSON output: %+v", doc)
		}
	})

	t.Run("text summary", func(t *testing.T) {
		out, _, err := runRule(t, root, "show", "no-fakes", "--format", "text")
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"Slug:", "Form:          detailed", "Statement:", "Promoted from: kinder-fake", "Detail:"} {
			if !strings.Contains(out, want) {
				t.Errorf("text output missing %q:\n%s", want, out)
			}
		}
		inline, _, err := runRule(t, root, "show", "inline-one", "--format", "text")
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(inline, "Detail:") {
			t.Fatalf("an inline rule must not print document fields:\n%s", inline)
		}
	})

	t.Run("yaml is the default", func(t *testing.T) {
		out, _, err := runRule(t, root, "show", "no-fakes")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, "slug: no-fakes") {
			t.Fatalf("default output is not YAML:\n%s", out)
		}
	})

	t.Run("reports an unresolvable source", func(t *testing.T) {
		// Written straight into the index: the verbs now refuse an
		// unresolvable source, so this is the state a hand edit produces.
		if _, _, err := runRule(t, root, "new", "ghosted", "--statement", "s"); err != nil {
			t.Fatal(err)
		}
		index := strings.Replace(readRuleIndex(t, root),
			"| ghosted | Draft | fleet | Stated | — | — |",
			"| ghosted | Draft | fleet | Stated | — | lesson:ghost |", 1)
		if err := os.WriteFile(rule.IndexPath(rule.RulesDir(root)), []byte(index), 0o644); err != nil {
			t.Fatal(err)
		}
		out, _, err := runRule(t, root, "show", "ghosted", "--format", "json")
		if err != nil {
			t.Fatal(err)
		}
		var doc ruleShowDoc
		if err := json.Unmarshal([]byte(out), &doc); err != nil {
			t.Fatal(err)
		}
		if len(doc.UnresolvedLinks) != 1 || doc.UnresolvedLinks[0] != "lesson:ghost" {
			t.Fatalf("unresolved = %v", doc.UnresolvedLinks)
		}
	})

	t.Run("reports a citing feature", func(t *testing.T) {
		featureDir := filepath.Join(root, "spec", "features", "some-feature")
		if err := os.MkdirAll(featureDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(featureDir, "README.md"),
			[]byte("# Feature: Some\n\nBound by rule:inline-one.\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		out, _, err := runRule(t, root, "show", "inline-one", "--format", "json")
		if err != nil {
			t.Fatal(err)
		}
		var doc ruleShowDoc
		if err := json.Unmarshal([]byte(out), &doc); err != nil {
			t.Fatal(err)
		}
		if len(doc.CitingFeatures) != 1 || doc.CitingFeatures[0] != "some-feature" {
			t.Fatalf("citing features = %v", doc.CitingFeatures)
		}
	})

	t.Run("rejects", func(t *testing.T) {
		cases := []struct {
			args     []string
			wantCode int
		}{
			{args: []string{"show"}, wantCode: exitcode.InvalidArgs},
			{args: []string{"show", "a", "b"}, wantCode: exitcode.InvalidArgs},
			{args: []string{"show", "no-fakes", "--format", "toml"}, wantCode: exitcode.InvalidArgs},
			{args: []string{"show", "missing"}, wantCode: exitcode.NotFound},
		}
		for _, tc := range cases {
			out, _, err := runRule(t, root, tc.args...)
			if got := exitCodeOf(err); got != tc.wantCode {
				t.Errorf("%v exit = %d, want %d", tc.args, got, tc.wantCode)
			}
			if tc.wantCode == exitcode.NotFound && out != "" {
				t.Errorf("a missing rule must print nothing to stdout, got %q", out)
			}
		}
	})
}

// ----- update -----

func TestRuleUpdate(t *testing.T) {
	root := setupRuleProject(t)
	if _, _, err := runRule(t, root, "new", "x", "--statement", "Always x.", "--why", "Because."); err != nil {
		t.Fatal(err)
	}
	// A hand-written note must survive every edit.
	path := rule.DetailPath(rule.RulesDir(root), "x")
	body := strings.Replace(readRuleDetail(t, root, "x"), "## Open Questions", "<!-- keep me -->\n\n## Open Questions", 1)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Run("row edits mirror into the document", func(t *testing.T) {
		if _, _, err := runRule(t, root, "update", "x", "--status", "active"); err != nil {
			t.Fatalf("update: %v", err)
		}
		if !strings.Contains(readRuleIndex(t, root), "| Active |") {
			t.Fatalf("index row not updated:\n%s", readRuleIndex(t, root))
		}
		got := readRuleDetail(t, root, "x")
		if !strings.Contains(got, "status: Active") || !strings.Contains(got, "**Status:** Active") {
			t.Fatalf("document mirror not updated:\n%s", got)
		}
		if _, _, err := runRule(t, root, "lint"); err != nil {
			t.Fatalf("the pair is not lint-clean after an update: %v", err)
		}
	})

	t.Run("edits preserve unrelated bytes", func(t *testing.T) {
		if _, _, err := runRule(t, root, "update", "x", "--statement", "Never x.", "--title", "Renamed X"); err != nil {
			t.Fatalf("update: %v", err)
		}
		got := readRuleDetail(t, root, "x")
		if !strings.Contains(got, "<!-- keep me -->") {
			t.Fatalf("update discarded a hand-written note:\n%s", got)
		}
		if !strings.Contains(got, "# Rule: Renamed X") || !strings.Contains(got, "**Statement:** Never x.") {
			t.Fatalf("update did not apply:\n%s", got)
		}
	})

	t.Run("sources are incremental", func(t *testing.T) {
		writeRuleDecision(t, root, "0001-a-decision")
		if _, _, err := runRule(t, root, "update", "x", "--add-source", "decision:0001"); err != nil {
			t.Fatalf("add-source: %v", err)
		}
		if !strings.Contains(readRuleIndex(t, root), "decision:0001") {
			t.Fatalf("source not added:\n%s", readRuleIndex(t, root))
		}
		if _, _, err := runRule(t, root, "update", "x", "--remove-source", "decision:0001"); err != nil {
			t.Fatalf("remove-source: %v", err)
		}
		if !strings.Contains(readRuleDetail(t, root, "x"), "**Sources:** "+rule.Sentinel) {
			t.Fatalf("empty source list did not fall back to the sentinel:\n%s", readRuleDetail(t, root, "x"))
		}
	})

	t.Run("enforcement and control are validated together", func(t *testing.T) {
		if _, _, err := runRule(t, root, "update", "x", "--enforcement", "Enforced"); exitCodeOf(err) != exitcode.InvalidArgs {
			t.Fatalf("raising the tier without a control must exit 2, got %v", err)
		}
		if !strings.Contains(readRuleDetail(t, root, "x"), "**Enforcement:** Stated") {
			t.Fatal("a rejected update must leave the artifact untouched")
		}
		if _, _, err := runRule(t, root, "update", "x", "--enforcement", "Enforced", "--control", "wb hook"); err != nil {
			t.Fatalf("update: %v", err)
		}
		// Once a control exists, raising the tier alone is fine.
		if _, _, err := runRule(t, root, "update", "x", "--enforcement", "Automated"); err != nil {
			t.Fatalf("update with an existing control: %v", err)
		}
		// Clearing the control under a control-requiring tier is refused.
		if _, _, err := runRule(t, root, "update", "x", "--control", ""); exitCodeOf(err) != exitcode.InvalidArgs {
			t.Fatal("clearing the control of an Automated rule must exit 2")
		}
	})

	t.Run("scope replacement", func(t *testing.T) {
		if _, _, err := runRule(t, root, "update", "x", "--scope", "product:sneat", "--scope", "path:**/*.go"); err != nil {
			t.Fatalf("update: %v", err)
		}
		if !strings.Contains(readRuleIndex(t, root), "product:sneat, path:**/*.go") {
			t.Fatalf("scope not replaced:\n%s", readRuleIndex(t, root))
		}
	})

	t.Run("document-only edits", func(t *testing.T) {
		if _, _, err := runRule(t, root, "update", "x", "--why", "A better reason.", "--exceptions", ""); err != nil {
			t.Fatalf("update: %v", err)
		}
		got := readRuleDetail(t, root, "x")
		if !strings.Contains(got, "**Why:** A better reason.") || !strings.Contains(got, "**Exceptions:** none") {
			t.Fatalf("document-only edits not applied:\n%s", got)
		}
	})

	t.Run("document-only edits are refused on an inline rule", func(t *testing.T) {
		if _, _, err := runRule(t, root, "new", "inline-two", "--statement", "s"); err != nil {
			t.Fatal(err)
		}
		_, _, err := runRule(t, root, "update", "inline-two", "--why", "x")
		if got := exitCodeOf(err); got != exitcode.InvalidState {
			t.Fatalf("exit = %d, want %d (err=%v)", got, exitcode.InvalidState, err)
		}
		if !strings.Contains(err.Error(), "rule expand") {
			t.Fatalf("the error should name the repair verb: %v", err)
		}
	})

	t.Run("rejects", func(t *testing.T) {
		cases := []struct {
			name     string
			args     []string
			wantCode int
		}{
			{name: "missing slug", args: []string{"update"}, wantCode: exitcode.InvalidArgs},
			{name: "two slugs", args: []string{"update", "a", "b"}, wantCode: exitcode.InvalidArgs},
			{name: "no edit flags", args: []string{"update", "x"}, wantCode: exitcode.InvalidArgs},
			{name: "empty statement", args: []string{"update", "x", "--statement", ""}, wantCode: exitcode.InvalidArgs},
			{name: "empty why", args: []string{"update", "x", "--why", ""}, wantCode: exitcode.InvalidArgs},
			{name: "bad status", args: []string{"update", "x", "--status", "Pending"}, wantCode: exitcode.InvalidArgs},
			{name: "bad enforcement", args: []string{"update", "x", "--enforcement", "Mandatory"}, wantCode: exitcode.InvalidArgs},
			{name: "bad scope", args: []string{"update", "x", "--scope", "team:platform"}, wantCode: exitcode.InvalidArgs},
			{name: "duplicate source", args: []string{"update", "x", "--add-source", "decision:0001", "--add-source", "decision:0001"}, wantCode: exitcode.InvalidArgs},
			{name: "absent source removal", args: []string{"update", "x", "--remove-source", "decision:9999"}, wantCode: exitcode.InvalidArgs},
			{name: "bad format", args: []string{"update", "x", "--status", "Draft", "--format", "toml"}, wantCode: exitcode.InvalidArgs},
			{name: "missing rule", args: []string{"update", "ghost", "--status", "Draft"}, wantCode: exitcode.NotFound},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				_, _, err := runRule(t, root, tc.args...)
				if got := exitCodeOf(err); got != tc.wantCode {
					t.Fatalf("exit = %d, want %d (err=%v)", got, tc.wantCode, err)
				}
			})
		}
	})
}

// Updating supersession pointers writes both documents' fields.
func TestRuleUpdateSupersession(t *testing.T) {
	root := setupRuleProject(t)
	for _, slug := range []string{"old", "new"} {
		if _, _, err := runRule(t, root, "new", slug, "--statement", "s", "--detailed"); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := runRule(t, root, "update", "new", "--supersedes", "old"); err != nil {
		t.Fatalf("update: %v", err)
	}
	if _, _, err := runRule(t, root, "update", "old", "--superseded-by", "new", "--status", "Superseded"); err != nil {
		t.Fatalf("update: %v", err)
	}
	if !strings.Contains(readRuleDetail(t, root, "new"), "**Supersedes:** old") {
		t.Fatalf("supersedes not written:\n%s", readRuleDetail(t, root, "new"))
	}
	if _, _, err := runRule(t, root, "lint"); err != nil {
		t.Fatalf("a consistent supersession pair is not lint-clean: %v", err)
	}
}

// ----- promote -----

func TestRulePromote(t *testing.T) {
	root := setupRuleProject(t)
	writeCanonicalLesson(t, root, "kinder-fake", "Assert against the real adapter, never a hand-rolled fake.")

	out, _, err := runRule(t, root, "promote", "--from-lesson", "kinder-fake", "no-fakes", "--format", "json")
	if err != nil {
		t.Fatalf("promote: %v", err)
	}
	var result rulePromoteResult
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, out)
	}
	// A promoted rule is detailed by default: the Lesson already carries the
	// reason a rule needs.
	if result.Slug != "no-fakes" || result.FromLesson != "kinder-fake" || result.Action != "promoted" || !result.Detailed {
		t.Fatalf("result = %+v", result)
	}
	body := readRuleDetail(t, root, "no-fakes")
	if !strings.Contains(body, "**Statement:** Assert against the real adapter, never a hand-rolled fake.") {
		t.Fatalf("statement not pre-filled from the Lesson's Control:\n%s", body)
	}
	if !strings.Contains(readRuleIndex(t, root), "lesson:kinder-fake") {
		t.Fatalf("promoted Lesson not recorded as a source:\n%s", readRuleIndex(t, root))
	}
	lessonBody, err := os.ReadFile(filepath.Join(root, "spec", "lessons", "kinder-fake", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(lessonBody), "**Promotes To:** rule:no-fakes") {
		t.Fatalf("Lesson not pointed at the rule:\n%s", lessonBody)
	}
	if _, _, err := runRule(t, root, "lint"); err != nil {
		t.Fatalf("promoted pair is not lint-clean: %v", err)
	}
}

func TestRulePromoteInline(t *testing.T) {
	root := setupRuleProject(t)
	writeCanonicalLesson(t, root, "kinder-fake", "Assert against the real adapter.")
	if _, _, err := runRule(t, root, "promote", "--from-lesson", "kinder-fake", "no-fakes", "--inline"); err != nil {
		t.Fatalf("promote --inline: %v", err)
	}
	if _, err := os.Stat(rule.DetailPath(rule.RulesDir(root), "no-fakes")); !os.IsNotExist(err) {
		t.Fatal("--inline must not write a detail document")
	}
	if _, _, err := runRule(t, root, "lint"); err != nil {
		t.Fatalf("an inline promotion is not lint-clean: %v", err)
	}
}

func TestRulePromoteOverridesAndTiers(t *testing.T) {
	root := setupRuleProject(t)
	writeCanonicalLesson(t, root, "kinder-fake", "Assert against the real adapter.")
	writeRuleDecision(t, root, "0001-a-decision")
	if _, _, err := runRule(t, root, "promote", "--from-lesson", "kinder-fake", "no-fakes",
		"--statement", "Never hand-roll a fake.", "--why", "Custom reason.",
		"--scope", "repo:specscore/specscore-cli", "--enforcement", "Enforced",
		"--source", "decision:0001", "--status", "Active"); err != nil {
		t.Fatalf("promote: %v", err)
	}
	body := readRuleDetail(t, root, "no-fakes")
	for _, want := range []string{
		"**Statement:** Never hand-roll a fake.",
		"**Why:** Custom reason.",
		"**Scope:** repo:specscore/specscore-cli",
		"**Enforcement:** Enforced",
		// The control defaults to the Lesson's Control when the tier needs one.
		"**Control:** Assert against the real adapter.",
		"**Sources:** lesson:kinder-fake, decision:0001",
		"**Status:** Active",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("promoted rule missing %q:\n%s", want, body)
		}
	}
}

// TestRulePromoteTriggerWritesTheHeaderLine covers item 2 of the
// progressive-discovery brief for the promote path, mirroring
// TestRuleNewTriggerWritesTheHeaderLine.
func TestRulePromoteTriggerWritesTheHeaderLine(t *testing.T) {
	root := setupRuleProject(t)
	writeCanonicalLesson(t, root, "kinder-fake", "Assert against the real adapter.")
	if _, _, err := runRule(t, root, "promote", "--from-lesson", "kinder-fake", "no-fakes",
		"--trigger", "about to hand-roll a fake instead of the real adapter"); err != nil {
		t.Fatalf("promote --trigger: %v", err)
	}
	body := readRuleDetail(t, root, "no-fakes")
	if !strings.Contains(body, "**Trigger:** about to hand-roll a fake instead of the real adapter") {
		t.Fatalf("Trigger header line not written:\n%s", body)
	}
	if _, _, err := runRule(t, root, "lint"); err != nil {
		t.Fatalf("a promoted rule with a short Trigger must stay lint-clean: %v", err)
	}
}

func TestRulePromoteRejects(t *testing.T) {
	root := setupRuleProject(t)
	writeCanonicalLesson(t, root, "kinder-fake", "Assert against the real adapter.")
	writeCanonicalLesson(t, root, "other-lesson", "—")
	if _, _, err := runRule(t, root, "promote", "--from-lesson", "kinder-fake", "no-fakes"); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name     string
		args     []string
		wantCode int
	}{
		{name: "missing rule slug", args: []string{"promote", "--from-lesson", "kinder-fake"}, wantCode: exitcode.InvalidArgs},
		{name: "two rule slugs", args: []string{"promote", "--from-lesson", "kinder-fake", "a", "b"}, wantCode: exitcode.InvalidArgs},
		{name: "missing --from-lesson", args: []string{"promote", "x"}, wantCode: exitcode.InvalidArgs},
		{name: "invalid rule slug", args: []string{"promote", "--from-lesson", "kinder-fake", "Not A Slug"}, wantCode: exitcode.InvalidArgs},
		{name: "bad format", args: []string{"promote", "--from-lesson", "kinder-fake", "x", "--format", "toml"}, wantCode: exitcode.InvalidArgs},
		{name: "bad scope", args: []string{"promote", "--from-lesson", "other-lesson", "x", "--scope", "team:x"}, wantCode: exitcode.InvalidArgs},
		{name: "missing lesson", args: []string{"promote", "--from-lesson", "ghost", "x"}, wantCode: exitcode.NotFound},
		// A Lesson carries exactly one promotion pointer.
		{name: "lesson already promoted", args: []string{"promote", "--from-lesson", "kinder-fake", "another-rule"}, wantCode: exitcode.InvalidState},
		// And an existing rule slug is a conflict, not a silent overwrite.
		{name: "existing rule slug", args: []string{"promote", "--from-lesson", "other-lesson", "no-fakes"}, wantCode: exitcode.Conflict},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := runRule(t, root, tc.args...)
			if got := exitCodeOf(err); got != tc.wantCode {
				t.Fatalf("exit = %d, want %d (err=%v)", got, tc.wantCode, err)
			}
		})
	}
}

// Re-promoting the same Lesson to the same rule with --force is the idempotent
// repair path, not a second promotion.
func TestRulePromoteSameTargetWithForce(t *testing.T) {
	root := setupRuleProject(t)
	writeCanonicalLesson(t, root, "kinder-fake", "Assert against the real adapter.")
	if _, _, err := runRule(t, root, "promote", "--from-lesson", "kinder-fake", "no-fakes"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runRule(t, root, "promote", "--from-lesson", "kinder-fake", "no-fakes", "--force"); err != nil {
		t.Fatalf("re-promote with --force: %v", err)
	}
	if _, _, err := runRule(t, root, "lint"); err != nil {
		t.Fatalf("re-promoted pair is not lint-clean: %v", err)
	}
}

func TestRulePromoteYAMLAndText(t *testing.T) {
	for _, format := range []string{"yaml", "text"} {
		t.Run(format, func(t *testing.T) {
			root := setupRuleProject(t)
			writeCanonicalLesson(t, root, "kinder-fake", "Assert against the real adapter.")
			out, _, err := runRule(t, root, "promote", "--from-lesson", "kinder-fake", "no-fakes", "--format", format)
			if err != nil {
				t.Fatalf("promote: %v", err)
			}
			if !strings.Contains(out, "no-fakes") {
				t.Fatalf("%s output = %q", format, out)
			}
		})
	}
}

// ----- delete -----

func TestRuleDelete(t *testing.T) {
	t.Run("unlinked inline rule deletes cleanly", func(t *testing.T) {
		root := setupRuleProject(t)
		if _, _, err := runRule(t, root, "new", "x"); err != nil {
			t.Fatal(err)
		}
		if _, _, err := runRule(t, root, "delete", "x"); err != nil {
			t.Fatalf("delete: %v", err)
		}
		index := readRuleIndex(t, root)
		if strings.Contains(index, "| x |") {
			t.Fatalf("index row not removed:\n%s", index)
		}
		if !strings.Contains(index, rule.IndexEmptyPlaceholder) {
			t.Fatalf("placeholder not restored:\n%s", index)
		}
	})

	t.Run("detailed rule removes its directory", func(t *testing.T) {
		root := setupRuleProject(t)
		if _, _, err := runRule(t, root, "new", "x", "--detailed"); err != nil {
			t.Fatal(err)
		}
		if _, _, err := runRule(t, root, "delete", "x"); err != nil {
			t.Fatalf("delete: %v", err)
		}
		if _, err := os.Stat(filepath.Join(rule.RulesDir(root), "x")); !os.IsNotExist(err) {
			t.Fatal("rule directory not removed")
		}
	})

	t.Run("refuses while a lesson still links", func(t *testing.T) {
		root := setupRuleProject(t)
		writeCanonicalLesson(t, root, "kinder-fake", "c")
		if _, _, err := runRule(t, root, "promote", "--from-lesson", "kinder-fake", "no-fakes"); err != nil {
			t.Fatal(err)
		}
		_, _, err := runRule(t, root, "delete", "no-fakes")
		if got := exitCodeOf(err); got != exitcode.InvalidState {
			t.Fatalf("exit = %d, want %d", got, exitcode.InvalidState)
		}
		if !strings.Contains(err.Error(), "lesson:kinder-fake") {
			t.Fatalf("error should name the blocker: %v", err)
		}
		if _, statErr := os.Stat(rule.DetailPath(rule.RulesDir(root), "no-fakes")); statErr != nil {
			t.Fatal("a refused delete must leave the artifact in place")
		}
	})

	t.Run("refuses while a skill still links", func(t *testing.T) {
		root := setupRuleProject(t)
		if _, _, err := runRule(t, root, "new", "x", "--detailed"); err != nil {
			t.Fatal(err)
		}
		writeRuleSkillFile(t, root, "go-hygiene", "---\nname: go-hygiene\n---\n\n# Go\n\n## Rules\n\n- rule:x\n")
		_, _, err := runRule(t, root, "delete", "x")
		if got := exitCodeOf(err); got != exitcode.InvalidState || !strings.Contains(err.Error(), "skill:go-hygiene") {
			t.Fatalf("exit = %d err = %v", got, err)
		}
	})

	t.Run("supersede-with repoints every incoming link", func(t *testing.T) {
		root := setupRuleProject(t)
		writeCanonicalLesson(t, root, "kinder-fake", "c")
		if _, _, err := runRule(t, root, "promote", "--from-lesson", "kinder-fake", "no-fakes"); err != nil {
			t.Fatal(err)
		}
		if _, _, err := runRule(t, root, "new", "successor", "--statement", "Never fake.", "--detailed"); err != nil {
			t.Fatal(err)
		}
		out, _, err := runRule(t, root, "delete", "no-fakes", "--supersede-with", "successor", "--format", "json")
		if err != nil {
			t.Fatalf("delete --supersede-with: %v", err)
		}
		var result ruleDeleteResult
		if err := json.Unmarshal([]byte(out), &result); err != nil {
			t.Fatalf("stdout is not JSON: %v\n%s", err, out)
		}
		if len(result.RewrittenLinks) != 1 || result.RewrittenLinks[0] != "lesson:kinder-fake" {
			t.Fatalf("rewritten = %v", result.RewrittenLinks)
		}
		lessonBody, _ := os.ReadFile(filepath.Join(root, "spec", "lessons", "kinder-fake", "README.md"))
		if !strings.Contains(string(lessonBody), "**Promotes To:** rule:successor") {
			t.Fatalf("lesson not repointed:\n%s", lessonBody)
		}
		if !strings.Contains(readRuleIndex(t, root), "lesson:kinder-fake") {
			t.Fatalf("successor did not inherit the source:\n%s", readRuleIndex(t, root))
		}
		if !strings.Contains(readRuleDetail(t, root, "successor"), "**Sources:** lesson:kinder-fake") {
			t.Fatalf("successor's document mirror not updated:\n%s", readRuleDetail(t, root, "successor"))
		}
		if _, _, err := runRule(t, root, "lint"); err != nil {
			t.Fatalf("repointed tree is not lint-clean: %v", err)
		}
	})

	t.Run("supersede-with repoints an inline successor", func(t *testing.T) {
		root := setupRuleProject(t)
		writeCanonicalLesson(t, root, "kinder-fake", "c")
		if _, _, err := runRule(t, root, "promote", "--from-lesson", "kinder-fake", "no-fakes", "--inline"); err != nil {
			t.Fatal(err)
		}
		if _, _, err := runRule(t, root, "new", "successor", "--statement", "Never fake."); err != nil {
			t.Fatal(err)
		}
		if _, _, err := runRule(t, root, "delete", "no-fakes", "--supersede-with", "successor"); err != nil {
			t.Fatalf("delete --supersede-with: %v", err)
		}
		if _, _, err := runRule(t, root, "lint"); err != nil {
			t.Fatalf("repointed tree is not lint-clean: %v", err)
		}
	})

	t.Run("supersede-with repoints rule relations", func(t *testing.T) {
		root := setupRuleProject(t)
		for _, slug := range []string{"old", "successor", "newer"} {
			if _, _, err := runRule(t, root, "new", slug, "--detailed"); err != nil {
				t.Fatal(err)
			}
		}
		if _, _, err := runRule(t, root, "update", "newer", "--supersedes", "old"); err != nil {
			t.Fatal(err)
		}
		if _, _, err := runRule(t, root, "delete", "old"); exitCodeOf(err) != exitcode.InvalidState {
			t.Fatal("a rule referenced by another rule must block deletion")
		}
		if _, _, err := runRule(t, root, "delete", "old", "--supersede-with", "successor"); err != nil {
			t.Fatalf("delete --supersede-with: %v", err)
		}
		if !strings.Contains(readRuleDetail(t, root, "newer"), "**Supersedes:** successor") {
			t.Fatalf("relation not repointed:\n%s", readRuleDetail(t, root, "newer"))
		}
	})

	t.Run("warns about prose citations it cannot rewrite", func(t *testing.T) {
		root := setupRuleProject(t)
		if _, _, err := runRule(t, root, "new", "x", "--detailed"); err != nil {
			t.Fatal(err)
		}
		if _, _, err := runRule(t, root, "new", "successor"); err != nil {
			t.Fatal(err)
		}
		featureDir := filepath.Join(root, "spec", "features", "some-feature")
		if err := os.MkdirAll(featureDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(featureDir, "README.md"),
			[]byte("# Feature: Some\n\nBound by rule:x.\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, errOut, err := runRule(t, root, "delete", "x", "--supersede-with", "successor")
		if err != nil {
			t.Fatalf("delete: %v", err)
		}
		if !strings.Contains(errOut, "feature:some-feature") {
			t.Fatalf("a prose citation must be reported on stderr, got %q", errOut)
		}
	})

	t.Run("yaml output", func(t *testing.T) {
		root := setupRuleProject(t)
		if _, _, err := runRule(t, root, "new", "x"); err != nil {
			t.Fatal(err)
		}
		out, _, err := runRule(t, root, "delete", "x", "--format", "yaml")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, "slug: x") {
			t.Fatalf("yaml output = %q", out)
		}
	})

	t.Run("rejects", func(t *testing.T) {
		root := setupRuleProject(t)
		if _, _, err := runRule(t, root, "new", "x"); err != nil {
			t.Fatal(err)
		}
		cases := []struct {
			name     string
			args     []string
			wantCode int
		}{
			{name: "missing slug", args: []string{"delete"}, wantCode: exitcode.InvalidArgs},
			{name: "two slugs", args: []string{"delete", "a", "b"}, wantCode: exitcode.InvalidArgs},
			{name: "self supersede", args: []string{"delete", "x", "--supersede-with", "x"}, wantCode: exitcode.InvalidArgs},
			{name: "unknown successor", args: []string{"delete", "x", "--supersede-with", "ghost"}, wantCode: exitcode.InvalidArgs},
			{name: "bad format", args: []string{"delete", "x", "--format", "toml"}, wantCode: exitcode.InvalidArgs},
			{name: "missing rule", args: []string{"delete", "ghost"}, wantCode: exitcode.NotFound},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				_, _, err := runRule(t, root, tc.args...)
				if got := exitCodeOf(err); got != tc.wantCode {
					t.Fatalf("exit = %d, want %d (err=%v)", got, tc.wantCode, err)
				}
			})
		}
	})
}

// ----- lint -----

func TestRuleLintCommand(t *testing.T) {
	root := setupRuleProject(t)
	if _, _, err := runRule(t, root, "new", "x", "--statement", "s"); err != nil {
		t.Fatal(err)
	}
	// Hand-written into the row: the verbs refuse an unresolvable source now,
	// so this is the state only a manual edit can reach — and exactly what lint
	// exists to catch.
	index := strings.Replace(readRuleIndex(t, root),
		"| x | Draft | fleet | Stated | — | — |",
		"| x | Draft | fleet | Stated | — | lesson:ghost |", 1)
	if err := os.WriteFile(rule.IndexPath(rule.RulesDir(root)), []byte(index), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Run("reports violations and exits nonzero", func(t *testing.T) {
		out, _, err := runRule(t, root, "lint")
		if got := exitCodeOf(err); got != exitcode.Conflict {
			t.Fatalf("exit = %d, want %d", got, exitcode.Conflict)
		}
		if !strings.Contains(out, "R-007") {
			t.Fatalf("stdout should name the failing rule:\n%s", out)
		}
	})

	t.Run("json output", func(t *testing.T) {
		out, _, _ := runRule(t, root, "lint", "--format", "json")
		var violations []map[string]any
		if err := json.Unmarshal([]byte(out), &violations); err != nil {
			t.Fatalf("stdout is not JSON: %v\n%s", err, out)
		}
		if len(violations) == 0 {
			t.Fatal("expected at least one violation in JSON output")
		}
	})

	t.Run("yaml output", func(t *testing.T) {
		out, _, _ := runRule(t, root, "lint", "--format", "yaml")
		if !strings.Contains(out, "R-007") {
			t.Fatalf("yaml output = %q", out)
		}
	})

	t.Run("clean tree exits zero", func(t *testing.T) {
		clean := strings.Replace(readRuleIndex(t, root), "| lesson:ghost |", "| — |", 1)
		if err := os.WriteFile(rule.IndexPath(rule.RulesDir(root)), []byte(clean), 0o644); err != nil {
			t.Fatal(err)
		}
		out, _, err := runRule(t, root, "lint")
		if err != nil {
			t.Fatalf("lint: %v", err)
		}
		if strings.TrimSpace(out) != "" {
			t.Fatalf("clean lint should print nothing, got %q", out)
		}
	})

	t.Run("json on a clean tree is an empty list", func(t *testing.T) {
		out, _, err := runRule(t, root, "lint", "--format", "json")
		if err != nil {
			t.Fatal(err)
		}
		if strings.TrimSpace(out) != "[]" {
			t.Fatalf("json = %q, want []", out)
		}
	})

	t.Run("fix repairs a drifted index", func(t *testing.T) {
		if _, _, err := runRule(t, root, "new", "y", "--detailed"); err != nil {
			t.Fatal(err)
		}
		index := strings.Replace(readRuleIndex(t, root), "[y](y/README.md)", "y", 1)
		if err := os.WriteFile(rule.IndexPath(rule.RulesDir(root)), []byte(index), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, _, err := runRule(t, root, "lint"); exitCodeOf(err) != exitcode.Conflict {
			t.Fatal("a missing link must fail lint")
		}
		if _, _, err := runRule(t, root, "lint", "--fix"); err != nil {
			t.Fatalf("lint --fix: %v", err)
		}
		if !strings.Contains(readRuleIndex(t, root), "[y](y/README.md)") {
			t.Fatalf("--fix did not restore the link:\n%s", readRuleIndex(t, root))
		}
	})

	t.Run("bad format", func(t *testing.T) {
		if _, _, err := runRule(t, root, "lint", "--format", "toml"); exitCodeOf(err) != exitcode.InvalidArgs {
			t.Fatal("invalid --format must exit 2")
		}
	})
}

// ----- shared behaviour -----

// Read verbs must never mutate: listing or showing a rule leaves the tree
// byte-identical.
func TestRuleReadVerbsDoNotMutate(t *testing.T) {
	root := setupRuleProject(t)
	if _, _, err := runRule(t, root, "new", "x", "--detailed"); err != nil {
		t.Fatal(err)
	}
	before := readRuleDetail(t, root, "x") + readRuleIndex(t, root)
	for _, args := range [][]string{{"list"}, {"show", "x"}} {
		if _, _, err := runRule(t, root, args...); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	if after := readRuleDetail(t, root, "x") + readRuleIndex(t, root); after != before {
		t.Fatal("a read verb mutated the tree")
	}
}

// Every verb resolves its project the same way, so a directory outside a
// SpecsCore project fails identically everywhere.
func TestRuleVerbsRejectAnUnresolvableProject(t *testing.T) {
	outside := t.TempDir()
	for _, args := range [][]string{
		{"new", "x"}, {"expand", "x"}, {"list"}, {"show", "x"},
		{"update", "x", "--status", "Draft"}, {"delete", "x"},
		{"promote", "--from-lesson", "l", "x"}, {"lint"},
	} {
		if _, _, err := runRule(t, outside, args...); err == nil {
			t.Errorf("%v should fail outside a SpecsCore project", args)
		}
	}
}

func TestResolveRulesDirUsesProjectFlag(t *testing.T) {
	root := setupRuleProject(t)
	got, err := resolveRulesDir(root)
	if err != nil {
		t.Fatalf("resolveRulesDir: %v", err)
	}
	if got != rule.RulesDir(root) {
		t.Fatalf("resolveRulesDir = %q, want %q", got, rule.RulesDir(root))
	}
	if _, err := resolveRulesDir(t.TempDir()); err == nil {
		t.Fatal("resolveRulesDir should reject a directory outside any SpecsCore project")
	}
}

func TestWriteRuleResultFormats(t *testing.T) {
	result := ruleWriteResult{Slug: "x", Form: "inline", Path: "/p", Status: "Draft", Action: "created"}
	for _, tc := range []struct{ format, want string }{
		{"text", "/p\n"},
		{"json", `"slug": "x"`},
		{"yaml", "slug: x"},
	} {
		cmd := &cobra.Command{}
		var out bytes.Buffer
		cmd.SetOut(&out)
		if err := writeRuleResult(cmd, tc.format, result, "/"); err != nil {
			t.Fatalf("writeRuleResult(%s): %v", tc.format, err)
		}
		if !strings.Contains(out.String(), tc.want) {
			t.Errorf("writeRuleResult(%s) = %q, want it to contain %q", tc.format, out.String(), tc.want)
		}
	}
}

func TestRuleFormName(t *testing.T) {
	if ruleFormName(true) != "detailed" || ruleFormName(false) != "inline" {
		t.Fatal("ruleFormName is wrong")
	}
}

// ----- MF-1: no mutating verb may step on a row it cannot read -----

// malformedRuleRow is the shape the review reproduced: a hand-written row whose
// Statement carries an unescaped `|`.
const malformedRuleRow = "| never-lose-me | Active | fleet | Enforced | CI | — | Never write a fake | it hides the contract. |"

// withMalformedRow injects the broken row into a project's index.
func withMalformedRow(t *testing.T, root string) {
	t.Helper()
	index := readRuleIndex(t, root)
	marker := rule.IndexSeparatorRow + "\n"
	if !strings.Contains(index, marker) {
		t.Fatal("fixture index has no separator row")
	}
	index = strings.Replace(index, marker, marker+malformedRuleRow+"\n", 1)
	index = strings.Replace(index, rule.IndexEmptyPlaceholder+"\n", "", 1)
	if err := os.WriteFile(rule.IndexPath(rule.RulesDir(root)), []byte(index), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Every mutating verb refuses while an unrelated row is unreadable, and leaves
// the row exactly where it found it. This is the blocker from the review: a
// benign `rule new innocent` used to delete `never-lose-me` and exit 0.
func TestMutatingVerbsRefuseWhileAnUnrelatedRowIsMalformed(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T, root string)
		args  []string
	}{
		{name: "new", args: []string{"new", "innocent", "--statement", "Unrelated new rule."}},
		{name: "expand", args: []string{"expand", "victim"}},
		{name: "update", args: []string{"update", "victim", "--status", "Active"}},
		{name: "delete", args: []string{"delete", "victim"}},
		{
			name: "promote",
			setup: func(t *testing.T, root string) {
				writeCanonicalLesson(t, root, "kinder-fake", "Assert against the real adapter.")
			},
			args: []string{"promote", "--from-lesson", "kinder-fake", "promoted"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := setupRuleProject(t)
			if _, _, err := runRule(t, root, "new", "victim", "--statement", "A rule that exists."); err != nil {
				t.Fatal(err)
			}
			if tc.setup != nil {
				tc.setup(t, root)
			}
			withMalformedRow(t, root)
			before := readRuleIndex(t, root)

			_, _, err := runRule(t, root, tc.args...)
			if got := exitCodeOf(err); got != exitcode.Conflict {
				t.Fatalf("exit = %d, want %d (err=%v)", got, exitcode.Conflict, err)
			}
			if !strings.Contains(err.Error(), "never-lose-me") {
				t.Fatalf("the refusal must name the broken row: %v", err)
			}
			if !strings.Contains(err.Error(), "rule lint --fix") {
				t.Fatalf("the refusal must name the sanctioned repair: %v", err)
			}
			if after := readRuleIndex(t, root); after != before {
				t.Fatalf("a refused verb must not touch the index:\n%s", after)
			}
			if !strings.Contains(readRuleIndex(t, root), malformedRuleRow) {
				t.Fatal("the malformed row was dropped — a rule vanished")
			}
		})
	}
}

// The one exception: the broken row IS the row this verb is writing.
func TestMutatingVerbMayReplaceTheMalformedRowItAddresses(t *testing.T) {
	root := setupRuleProject(t)
	if _, _, err := runRule(t, root, "new", "seed", "--statement", "Seed."); err != nil {
		t.Fatal(err)
	}
	withMalformedRow(t, root)
	if _, _, err := runRule(t, root, "new", "never-lose-me",
		"--statement", "Never write a fake; it hides the contract.", "--force"); err != nil {
		t.Fatalf("a verb addressing the broken row should proceed: %v", err)
	}
	got := readRuleIndex(t, root)
	if strings.Contains(got, malformedRuleRow) {
		t.Fatalf("the addressed row should have been replaced:\n%s", got)
	}
	if _, _, err := runRule(t, root, "lint"); err != nil {
		t.Fatalf("the repaired tree is not lint-clean: %v", err)
	}
}

// `--fix` repairs the unambiguous case and reports it; it never drops the row.
func TestRuleLintFixRepairsAnUnescapedPipeAndNeverDrops(t *testing.T) {
	root := setupRuleProject(t)
	if _, _, err := runRule(t, root, "new", "seed", "--statement", "Seed."); err != nil {
		t.Fatal(err)
	}
	withMalformedRow(t, root)

	out, _, err := runRule(t, root, "lint")
	if exitCodeOf(err) != exitcode.Conflict {
		t.Fatalf("a malformed row must fail lint, got %v", err)
	}
	for _, want := range []string{"R-003", "never-lose-me", "preserved verbatim", "no verb will drop it"} {
		if !strings.Contains(out, want) {
			t.Errorf("the finding must say %q:\n%s", want, out)
		}
	}

	if _, _, err := runRule(t, root, "lint", "--fix"); err != nil {
		t.Fatalf("lint --fix: %v", err)
	}
	got := readRuleIndex(t, root)
	if !strings.Contains(got, `Never write a fake \| it hides the contract.`) {
		t.Fatalf("--fix did not repair the row by escaping the pipe:\n%s", got)
	}
	if _, _, err := runRule(t, root, "lint"); err != nil {
		t.Fatalf("the repaired tree is not lint-clean: %v", err)
	}
	// And the rule still means what it meant.
	out, _, err = runRule(t, root, "show", "never-lose-me", "--format", "json")
	if err != nil {
		t.Fatal(err)
	}
	var doc ruleShowDoc
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Statement != "Never write a fake | it hides the contract." {
		t.Fatalf("statement = %q", doc.Statement)
	}
}

// A row `--fix` cannot repair unambiguously survives the fix pass untouched and
// keeps being reported.
func TestRuleLintFixPreservesAnUnrepairableRow(t *testing.T) {
	root := setupRuleProject(t)
	if _, _, err := runRule(t, root, "new", "seed", "--statement", "Seed."); err != nil {
		t.Fatal(err)
	}
	unrepairable := "| broken | Pending | fleet | Stated | — | — | a | b |"
	index := strings.Replace(readRuleIndex(t, root), rule.IndexSeparatorRow+"\n",
		rule.IndexSeparatorRow+"\n"+unrepairable+"\n", 1)
	if err := os.WriteFile(rule.IndexPath(rule.RulesDir(root)), []byte(index), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runRule(t, root, "lint", "--fix"); exitCodeOf(err) != exitcode.Conflict {
		t.Fatal("an unrepairable row must still fail lint after --fix")
	}
	if !strings.Contains(readRuleIndex(t, root), unrepairable) {
		t.Fatalf("--fix dropped a row it could not repair:\n%s", readRuleIndex(t, root))
	}
}

// ----- MF-3: an unreadable Scope fails toward binding -----

func TestRuleListReportsAnUnparseableScopeInsteadOfHidingIt(t *testing.T) {
	root := setupRuleProject(t)
	if _, _, err := runRule(t, root, "new", "corrupt", "--statement", "Might bind you."); err != nil {
		t.Fatal(err)
	}
	index := strings.Replace(readRuleIndex(t, root), "| fleet |", "| team:platform |", 1)
	if err := os.WriteFile(rule.IndexPath(rule.RulesDir(root)), []byte(index), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		args     []string
		wantCode int
	}{
		// A plain inventory reports the flag and exits 0; a scope query that
		// could not evaluate the scope it needed exits 1.
		{args: []string{"list"}, wantCode: 0},
		{args: []string{"list", "--applies-to", "internal/cli/x.go"}, wantCode: exitcode.Conflict},
		{args: []string{"list", "--scope", "fleet"}, wantCode: exitcode.Conflict},
	} {
		args := tc.args
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			out, errOut, err := runRule(t, root, args...)
			if got := exitCodeOf(err); got != tc.wantCode {
				t.Fatalf("exit = %d, want %d (err=%v)", got, tc.wantCode, err)
			}
			if !strings.Contains(out, "corrupt") {
				t.Fatalf("the rule must still be listed — it might bind:\n%s", out)
			}
			if !strings.Contains(errOut, "team:platform") {
				t.Fatalf("stderr must name the bad scope text:\n%s", errOut)
			}
		})
	}

	out, _, _ := runRule(t, root, "list", "--format", "json")
	var entries []ruleListEntry
	if err := json.Unmarshal([]byte(out), &entries); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, out)
	}
	if len(entries) != 1 || entries[0].ScopeError == "" {
		t.Fatalf("the entry must be flagged scope_error: %+v", entries)
	}
}

// ----- SHOULD-FIX regressions -----

func TestRuleScopeFilterIsCaseInsensitive(t *testing.T) {
	root := setupRuleProject(t)
	if _, _, err := runRule(t, root, "new", "x", "--statement", "s", "--scope", "fleet"); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"fleet", "Fleet", "FLEET"} {
		out, _, err := runRule(t, root, "list", "--scope", value)
		if err != nil {
			t.Fatalf("--scope %s: %v", value, err)
		}
		if !strings.Contains(out, "x") {
			t.Fatalf("--scope %s matched nothing, though the help promises case-insensitive", value)
		}
	}
}

// An inline rule has nowhere to name a successor, so parking one at Superseded
// is refused rather than silently producing a retired rule with no forwarding
// address.
func TestInlineSupersededIsRefusedAndDetected(t *testing.T) {
	root := setupRuleProject(t)
	if _, _, err := runRule(t, root, "new", "x", "--statement", "s"); err != nil {
		t.Fatal(err)
	}

	_, _, err := runRule(t, root, "update", "x", "--status", "Superseded")
	if got := exitCodeOf(err); got != exitcode.InvalidState {
		t.Fatalf("exit = %d, want %d (err=%v)", got, exitcode.InvalidState, err)
	}
	if !strings.Contains(err.Error(), "rule expand") {
		t.Fatalf("the refusal must name the repair verb: %v", err)
	}
	if _, _, err := runRule(t, root, "new", "y", "--status", "Superseded"); exitCodeOf(err) != exitcode.InvalidState {
		t.Fatal("`rule new --status Superseded` inline must be refused too")
	}

	// A tree that already contains one is reported.
	index := strings.Replace(readRuleIndex(t, root), "| x | Draft |", "| x | Superseded |", 1)
	if err := os.WriteFile(rule.IndexPath(rule.RulesDir(root)), []byte(index), 0o644); err != nil {
		t.Fatal(err)
	}
	out, _, err := runRule(t, root, "lint")
	if exitCodeOf(err) != exitcode.Conflict {
		t.Fatalf("an inline Superseded row must fail lint, got %v", err)
	}
	if !strings.Contains(out, "R-009") || !strings.Contains(out, "rule expand") {
		t.Fatalf("want an R-009 finding naming the repair:\n%s", out)
	}
}

// A typed source that does not resolve is refused at write time, the way a
// duplicate and an absent removal already are.
func TestUnresolvableSourcesAreRefusedAtWriteTime(t *testing.T) {
	root := setupRuleProject(t)
	if _, _, err := runRule(t, root, "new", "x", "--statement", "s"); err != nil {
		t.Fatal(err)
	}
	cases := [][]string{
		{"new", "y", "--source", "lesson:ghost"},
		{"new", "z", "--source", "idea:ghost"},
		{"new", "w", "--source", "decision:9999"},
		{"update", "x", "--add-source", "lesson:ghost"},
	}
	for _, args := range cases {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			_, _, err := runRule(t, root, args...)
			if got := exitCodeOf(err); got != exitcode.InvalidArgs {
				t.Fatalf("exit = %d, want %d (err=%v)", got, exitcode.InvalidArgs, err)
			}
		})
	}
	// The tree is still clean: nothing lint-dirty was written.
	if _, _, err := runRule(t, root, "lint"); err != nil {
		t.Fatalf("a refused write must leave the tree clean: %v", err)
	}
	// A resolvable source is still accepted.
	writeCanonicalLesson(t, root, "real-lesson", "c")
	if _, _, err := runRule(t, root, "promote", "--from-lesson", "real-lesson", "promoted"); err != nil {
		t.Fatalf("a resolvable source must be accepted: %v", err)
	}
	// And a free URL is never resolved locally.
	if _, _, err := runRule(t, root, "update", "x", "--add-source", "https://example.com/x"); err != nil {
		t.Fatalf("a URL source must be accepted without resolution: %v", err)
	}
}

// The successor records what it replaced, so the prose references the verb just
// warned about have a trail back.
func TestDeleteSupersedeWithLeavesABreadcrumb(t *testing.T) {
	root := setupRuleProject(t)
	if _, _, err := runRule(t, root, "new", "old", "--statement", "Old.", "--detailed"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runRule(t, root, "new", "successor", "--statement", "New.", "--detailed"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runRule(t, root, "delete", "old", "--supersede-with", "successor"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if !strings.Contains(readRuleDetail(t, root, "successor"), "**Supersedes:** old") {
		t.Fatalf("the successor records no forwarding address:\n%s", readRuleDetail(t, root, "successor"))
	}
}

// Structured output is machine-portable: repo-relative paths, and the em-dash
// storage sentinel never reaches a consumer.
func TestStructuredOutputIsPortable(t *testing.T) {
	root := setupRuleProject(t)
	if _, _, err := runRule(t, root, "new", "x", "--statement", "s", "--detailed"); err != nil {
		t.Fatal(err)
	}

	out, _, err := runRule(t, root, "show", "x", "--format", "json")
	if err != nil {
		t.Fatal(err)
	}
	var doc ruleShowDoc
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.IndexPath != "spec/rules/README.md" || doc.DetailPath != "spec/rules/x/README.md" {
		t.Fatalf("paths are not repo-relative: %q / %q", doc.IndexPath, doc.DetailPath)
	}
	if strings.Contains(out, rule.Sentinel) {
		t.Fatalf("the em-dash sentinel leaked into structured output:\n%s", out)
	}
	if doc.Control != "" || doc.Supersedes != "" {
		t.Fatalf("an empty field must be the empty string, got %q / %q", doc.Control, doc.Supersedes)
	}

	out, _, err = runRule(t, root, "new", "y", "--statement", "s", "--format", "json")
	if err != nil {
		t.Fatal(err)
	}
	var result ruleWriteResult
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatal(err)
	}
	if result.Path != "spec/rules/README.md" {
		t.Fatalf("write result path is not repo-relative: %q", result.Path)
	}

	// Text output keeps the absolute path: that one is for a human's editor.
	out, _, err = runRule(t, root, "new", "z", "--statement", "s")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(strings.TrimSpace(out), "/") {
		t.Fatalf("text output should stay absolute, got %q", out)
	}
}

// ----- follow-up round: a broken row is present, not absent -----

// emptyIdentityRow parses to no slug at all, so `--fix` can never repair it —
// the shape that used to wedge the group by recommending a fixer that could not
// help.
const emptyIdentityRow = "|  | Draft | fleet | Stated | — | — | Nobody can address this row. |"

func withRowText(t *testing.T, root, text string) {
	t.Helper()
	index := readRuleIndex(t, root)
	marker := rule.IndexSeparatorRow + "\n"
	index = strings.Replace(index, marker, marker+text+"\n", 1)
	index = strings.Replace(index, rule.IndexEmptyPlaceholder+"\n", "", 1)
	if err := os.WriteFile(rule.IndexPath(rule.RulesDir(root)), []byte(index), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A row lint just named must not be reported as absent by the verbs.
func TestVerbsReportABrokenRowAsPresent(t *testing.T) {
	for _, args := range [][]string{
		{"show", "never-lose-me"},
		{"update", "never-lose-me", "--status", "Active"},
		{"delete", "never-lose-me"},
	} {
		t.Run(args[0], func(t *testing.T) {
			root := setupRuleProject(t)
			if _, _, err := runRule(t, root, "new", "seed", "--statement", "Seed."); err != nil {
				t.Fatal(err)
			}
			withRowText(t, root, malformedRuleRow)
			_, _, err := runRule(t, root, args...)
			if got := exitCodeOf(err); got != exitcode.InvalidState {
				t.Fatalf("exit = %d, want %d (err=%v)", got, exitcode.InvalidState, err)
			}
			msg := err.Error()
			if strings.Contains(msg, "not listed") {
				t.Fatalf("a present-but-broken row must not be reported as absent: %v", err)
			}
			for _, want := range []string{"does not parse", "line "} {
				if !strings.Contains(msg, want) {
					t.Errorf("message must say %q: %v", want, err)
				}
			}
			if !strings.Contains(msg, "rule lint --fix") {
				t.Errorf("a repairable row must name --fix: %v", err)
			}
		})
	}
	// A genuinely absent rule still reports absence, with exit 3.
	root := setupRuleProject(t)
	if _, _, err := runRule(t, root, "new", "seed", "--statement", "Seed."); err != nil {
		t.Fatal(err)
	}
	_, _, err := runRule(t, root, "show", "ghost")
	if got := exitCodeOf(err); got != exitcode.NotFound || !strings.Contains(err.Error(), "not listed") {
		t.Fatalf("an absent rule must still be 3/not listed: %d %v", got, err)
	}
}

// Creating over a preserved broken row is a conflict, not a silent overwrite.
func TestRuleNewOverABrokenRowNeedsForce(t *testing.T) {
	root := setupRuleProject(t)
	if _, _, err := runRule(t, root, "new", "seed", "--statement", "Seed."); err != nil {
		t.Fatal(err)
	}
	withRowText(t, root, malformedRuleRow)
	before := readRuleIndex(t, root)

	_, _, err := runRule(t, root, "new", "never-lose-me", "--statement", "Replacement.")
	if got := exitCodeOf(err); got != exitcode.Conflict {
		t.Fatalf("exit = %d, want %d (err=%v)", got, exitcode.Conflict, err)
	}
	if !strings.Contains(err.Error(), "Never write a fake") {
		t.Fatalf("the refusal must quote the line it would replace: %v", err)
	}
	if readRuleIndex(t, root) != before {
		t.Fatal("a refused create must not touch the index")
	}
	if _, _, err := runRule(t, root, "new", "never-lose-me", "--statement", "Replacement.", "--force"); err != nil {
		t.Fatalf("--force must replace it: %v", err)
	}
	if strings.Contains(readRuleIndex(t, root), malformedRuleRow) {
		t.Fatal("--force did not replace the broken row")
	}
	// promote takes the same guard.
	root2 := setupRuleProject(t)
	writeCanonicalLesson(t, root2, "kinder-fake", "c")
	if _, _, err := runRule(t, root2, "new", "seed", "--statement", "Seed."); err != nil {
		t.Fatal(err)
	}
	withRowText(t, root2, malformedRuleRow)
	if _, _, err := runRule(t, root2, "promote", "--from-lesson", "kinder-fake", "never-lose-me"); exitCodeOf(err) != exitcode.Conflict {
		t.Fatal("promote over a broken row must need --force too")
	}
}

// A row nobody can address must name the one repair that exists for it.
func TestEmptyIdentityRowNamesItsOnlyRepair(t *testing.T) {
	root := setupRuleProject(t)
	if _, _, err := runRule(t, root, "new", "seed", "--statement", "Seed."); err != nil {
		t.Fatal(err)
	}
	withRowText(t, root, emptyIdentityRow)

	_, _, err := runRule(t, root, "new", "innocent", "--statement", "Unrelated.")
	if got := exitCodeOf(err); got != exitcode.Conflict {
		t.Fatalf("exit = %d, want %d", got, exitcode.Conflict)
	}
	msg := err.Error()
	if !strings.Contains(msg, "edit that line in the index by hand") {
		t.Fatalf("the message must name the only repair: %v", err)
	}
	if strings.Contains(msg, "rule lint --fix") {
		t.Fatalf("--fix cannot repair this shape and must not be recommended: %v", err)
	}
	if !strings.Contains(msg, "line ") {
		t.Fatalf("the message must name the line: %v", err)
	}
	// And the row survives a --fix pass, still reported.
	if _, _, err := runRule(t, root, "lint", "--fix"); exitCodeOf(err) != exitcode.Conflict {
		t.Fatal("an unrepairable row must still fail lint after --fix")
	}
	if !strings.Contains(readRuleIndex(t, root), "Nobody can address this row.") {
		t.Fatal("--fix dropped a row it could not repair")
	}
}

// ----- follow-up round: the scope_error exit code follows the question -----

func TestScopeErrorExitCodeFollowsTheQuestion(t *testing.T) {
	root := setupRuleProject(t)
	if _, _, err := runRule(t, root, "new", "corrupt", "--statement", "Might bind you."); err != nil {
		t.Fatal(err)
	}
	index := strings.Replace(readRuleIndex(t, root), "| fleet |", "| team:platform |", 1)
	if err := os.WriteFile(rule.IndexPath(rule.RulesDir(root)), []byte(index), 0o644); err != nil {
		t.Fatal(err)
	}

	// Inventory: flagged, but exit 0 — one bad row must not redden every
	// stream start.
	for _, args := range [][]string{{"list"}, {"show", "corrupt"}} {
		t.Run("inventory "+args[0], func(t *testing.T) {
			out, errOut, err := runRule(t, root, args...)
			if err != nil {
				t.Fatalf("an inventory must exit 0: %v", err)
			}
			if !strings.Contains(out, "corrupt") {
				t.Fatalf("the rule must still appear:\n%s", out)
			}
			if args[0] == "list" && !strings.Contains(errOut, "team:platform") {
				t.Fatalf("stderr must name the bad scope: %q", errOut)
			}
		})
	}

	// Binding questions: the answer is unsound, so they fail.
	for _, args := range [][]string{
		{"list", "--applies-to", "internal/cli/x.go"},
		{"list", "--scope", "fleet"},
	} {
		t.Run("binding "+args[1], func(t *testing.T) {
			out, _, err := runRule(t, root, args...)
			if got := exitCodeOf(err); got != exitcode.Conflict {
				t.Fatalf("exit = %d, want %d (err=%v)", got, exitcode.Conflict, err)
			}
			if !strings.Contains(out, "corrupt") {
				t.Fatalf("the rule must still be listed:\n%s", out)
			}
		})
	}

	// `show` carries the flag in structured output and in text.
	out, _, err := runRule(t, root, "show", "corrupt", "--format", "json")
	if err != nil {
		t.Fatal(err)
	}
	var doc ruleShowDoc
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.ScopeError == "" {
		t.Fatalf("show must carry scope_error: %+v", doc)
	}
	text, _, err := runRule(t, root, "show", "corrupt", "--format", "text")
	if err != nil || !strings.Contains(text, "does not parse") {
		t.Fatalf("text output must surface the scope failure:\n%s", text)
	}
	// A healthy rule carries no flag.
	if _, _, err := runRule(t, root, "new", "healthy", "--statement", "s"); err != nil {
		t.Fatal(err)
	}
	out, _, err = runRule(t, root, "show", "healthy", "--format", "json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.ScopeError != "" {
		t.Fatalf("a healthy rule must carry no scope_error: %q", doc.ScopeError)
	}
}
