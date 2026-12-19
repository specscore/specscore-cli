package lint

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/specscore/specscore-cli/pkg/projectdef"
)

func TestCanonicalDomainMigration_LegacySpecscoreMDWarnsAndFixesToOrg(t *testing.T) {
	projectRoot := t.TempDir()
	specRoot := filepath.Join(projectRoot, "spec")

	// Write a specscore.yaml with legacy specscore.md schema header.
	cfgPath := filepath.Join(projectRoot, projectdef.SpecConfigFile)
	cfgBody := projectdef.LegacyDomainSchemaHeader + "\n\nproject:\n  title: Demo\n"
	if err := os.WriteFile(cfgPath, []byte(cfgBody), 0o644); err != nil {
		t.Fatal(err)
	}

	// Write a feature README with legacy specscore.md format + adherence footer.
	featDir := filepath.Join(specRoot, "features", "login")
	if err := os.MkdirAll(featDir, 0o755); err != nil {
		t.Fatal(err)
	}
	featPath := filepath.Join(featDir, "README.md")
	featBody := `---
format: https://specscore.md/feature-specification
status: Draft
---

# Feature: Login

**Status:** Draft

## Summary

Sign in.

## Open Questions

None at this time.

---
*This document follows the https://specscore.md/feature-specification*
`
	if err := os.WriteFile(featPath, []byte(featBody), 0o644); err != nil {
		t.Fatal(err)
	}

	// Write a lesson README with legacy specscore.md format, occurrence schema, and footer.
	lessonDir := filepath.Join(specRoot, "lessons", "sample-lesson")
	if err := os.MkdirAll(filepath.Join(lessonDir, "occurrences"), 0o755); err != nil {
		t.Fatal(err)
	}
	lessonPath := filepath.Join(lessonDir, "README.md")
	lessonBody := `---
format: https://specscore.md/lesson-specification
status: Recorded
---

# Lesson: Sample

**Status:** Recorded
**Date:** 2026-12-18
**Classification:** tooling

## Lesson

Always verify canonical URLs.

## Process Gap

Missing domain migration fixer.

## Tracking

- **Occurrence store:** ` + "`occurrences/`" + `
- **Recurrence metadata:** derived from child JSON; never hand-maintained here.
- **Occurrence schema:** ` + "`https://specscore.md/new/lesson-occurrence.schema.json`" + `

## Open Questions

None at this time.

---
*This document follows the https://specscore.md/lesson-specification*
`
	if err := os.WriteFile(lessonPath, []byte(lessonBody), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. Check: legacy specscore.md emits warnings (not errors) for format-field and adherence-footer.
	fc := newFormatFieldChecker(projectRoot)
	fViolations, err := fc.check(specRoot)
	if err != nil {
		t.Fatalf("format-field check: %v", err)
	}
	if len(fViolations) != 2 {
		t.Fatalf("expected 2 format-field warnings, got %d: %+v", len(fViolations), fViolations)
	}
	for _, v := range fViolations {
		if v.Severity != "warning" {
			t.Errorf("expected warning severity for legacy domain, got %q: %+v", v.Severity, v)
		}
	}

	ac := newAdherenceFooterChecker(projectRoot)
	aViolations, err := ac.check(specRoot)
	if err != nil {
		t.Fatalf("adherence-footer check: %v", err)
	}
	if len(aViolations) != 2 {
		t.Fatalf("expected 2 adherence-footer warnings, got %d: %+v", len(aViolations), aViolations)
	}
	for _, v := range aViolations {
		if v.Severity != "warning" {
			t.Errorf("expected warning severity for legacy domain footer, got %q: %+v", v.Severity, v)
		}
	}

	// 2. Fix: format-field fixer + adherence-footer fixer rewrite all URLs to specscore.org.
	if err := fc.(fixer).fix(specRoot); err != nil {
		t.Fatalf("format-field fix: %v", err)
	}
	if err := ac.(fixer).fix(specRoot); err != nil {
		t.Fatalf("adherence-footer fix: %v", err)
	}

	// Verify specscore.yaml header rewritten.
	gotCfg, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(gotCfg), projectdef.SchemaHeader+"\n") {
		t.Errorf("specscore.yaml header not migrated: %q", string(gotCfg))
	}

	// Verify feature README rewritten.
	gotFeat, err := os.ReadFile(featPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(gotFeat), "specscore.md") {
		t.Errorf("feature README still contains specscore.md:\n%s", string(gotFeat))
	}
	if !strings.Contains(string(gotFeat), "format: https://specscore.org/feature-specification") ||
		!strings.Contains(string(gotFeat), "*This document follows the https://specscore.org/feature-specification*") {
		t.Errorf("feature README missing canonical specscore.org URLs:\n%s", string(gotFeat))
	}

	// Verify lesson README rewritten (format, occurrence schema, footer).
	gotLesson, err := os.ReadFile(lessonPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(gotLesson), "specscore.md") {
		t.Errorf("lesson README still contains specscore.md:\n%s", string(gotLesson))
	}
	if !strings.Contains(string(gotLesson), "https://specscore.org/new/lesson-occurrence.schema.json") {
		t.Errorf("lesson README missing canonical occurrence schema URL:\n%s", string(gotLesson))
	}

	// 3. Re-check: zero violations after fix.
	if vs, err := fc.check(specRoot); err != nil || len(vs) != 0 {
		t.Errorf("expected 0 format-field violations after fix, got %v (err=%v)", vs, err)
	}
	if vs, err := ac.check(specRoot); err != nil || len(vs) != 0 {
		t.Errorf("expected 0 adherence-footer violations after fix, got %v (err=%v)", vs, err)
	}
}

func TestCanonicalDomainMigration_EdgeCasesAndErrors(t *testing.T) {
	if isLegacyFormatURL("https://example.com/x", "https://example.com/x") {
		t.Error("expected non-specscore.org URL not to be treated as legacy")
	}

	// Single-line specscore.yaml without trailing newline.
	out, changed := replaceLegacySpecConfigHeaderLine([]byte(projectdef.LegacyDomainSchemaHeader))
	if !changed || string(out) != projectdef.SchemaHeader {
		t.Errorf("single-line header: changed=%v out=%q", changed, string(out))
	}

	// CRLF specscore.yaml header.
	out, changed = replaceLegacySpecConfigHeaderLine([]byte(projectdef.LegacySchemaHeader + "\r\nproject:\r\n"))
	if !changed || string(out) != projectdef.SchemaHeader+"\r\nproject:\r\n" {
		t.Errorf("CRLF header: changed=%v out=%q", changed, string(out))
	}

	// Walk error in formatFieldChecker.fix (unreadable features dir).
	unreadableRoot := t.TempDir()
	unreadableSpec := filepath.Join(unreadableRoot, "spec")
	unreadableFeats := filepath.Join(unreadableSpec, "features")
	if err := os.MkdirAll(unreadableFeats, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(unreadableFeats, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(unreadableFeats, 0o755) })
	if err := newFormatFieldChecker(unreadableRoot).(fixer).fix(unreadableSpec); err == nil {
		t.Error("expected walk error for unreadable features directory")
	}

	// Write error in formatFieldChecker.fix across two legacy feature files (hits writeErr early return).
	roRoot := t.TempDir()
	roSpec := filepath.Join(roRoot, "spec")
	for _, slug := range []string{"a", "b"} {
		dir := filepath.Join(roSpec, "features", slug)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, "README.md")
		body := "---\nformat: https://specscore.md/feature-specification\nstatus: Draft\n---\n\n# Feature: " + slug + "\n"
		if err := os.WriteFile(p, []byte(body), 0o444); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(dir, 0o555); err != nil {
			t.Fatal(err)
		}
		d := dir
		t.Cleanup(func() { _ = os.Chmod(d, 0o755) })
	}
	if err := newFormatFieldChecker(roRoot).(fixer).fix(roSpec); err == nil {
		t.Error("expected write error for read-only feature directories")
	}

	// Write error in MigrateWithProjectRoot when specscore.yaml is read-only.
	migRoot := t.TempDir()
	migSpec := filepath.Join(migRoot, "spec")
	if err := os.MkdirAll(migSpec, 0o755); err != nil {
		t.Fatal(err)
	}
	migCfg := filepath.Join(migRoot, projectdef.SpecConfigFile)
	if err := os.WriteFile(migCfg, []byte(projectdef.LegacyDomainSchemaHeader+"\n"), 0o444); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(migRoot, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(migRoot, 0o755) })
	if _, err := MigrateWithProjectRoot(migRoot, migSpec); err == nil {
		t.Error("expected write error from MigrateWithProjectRoot for read-only specscore.yaml")
	}
}
