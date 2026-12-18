package cli

// Fixtures and observation for the lifecycle differential and property tests.
//
// A fixture is a staged project holding one artifact at a known status, built
// once with the package's own staging helpers (stageActiveIdea, stagePlan, ...)
// and kept as a template. Every case copies the template to a scratch
// directory, runs the real `specscore <kind> change-status` through the root
// command, and diffs the tree to observe what the command did.

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/specscore/specscore-cli/pkg/lesson"
	"github.com/specscore/specscore-cli/pkg/lint"
)

// lcVerb maps a protocol kind to its CLI command group.
var lcVerb = map[string]string{
	"idea": "idea", "feature": "feature", "plan": "plan", "decision": "decision",
	"seed": "sidekick", "task": "task", "issue": "issue", "lesson": "lesson",
}

// lcKinds lists the protocol kinds in a fixed order.
var lcKinds = []string{"idea", "feature", "plan", "decision", "seed", "task", "issue", "lesson"}

// lcState holds the oracle's state inputs, as realized on disk by a fixture.
type lcState struct {
	IdeaType              string
	PromotesTo            string
	FeatureStatuses       []string
	CurrentSeverity       *string
	ReceiptDisproved      *bool
	ControlNamesMechanism *bool
}

// lcFixture is one staged template.
type lcFixture struct {
	Kind     string
	Shape    string
	Dir      string // template root, copied for every case
	ID       string // change-status positional argument
	Artifact string // slash-separated path of the artifact, relative to Dir
	From     string // status on disk, verbatim
	// Successor is an existing artifact of the same kind, usable as
	// --successor; "" when the fixture stages none.
	Successor string
	State     lcState
	// Checked is true when the template was verified lint-clean. An unchecked
	// template carries a status lint rejects where it sits (a Decision
	// disposition outside archived/, a terminal seed in seeds/); it exercises
	// the refusal path, which runs before any lint.
	Checked bool
}

// lcRelint migrates, runs `spec lint --fix`, and fails on any error-severity
// finding left: the same tail every staging helper in this package runs.
func lcRelint(t *testing.T, root string) {
	t.Helper()
	migrateTree(t, root)
	specRoot := filepath.Join(root, "spec")
	// A second --fix pass settles fixes that depend on each other (an Idea
	// re-derived from a Feature whose index row the first pass rewrote).
	for range 2 {
		if _, err := lint.Lint(lint.Options{SpecRoot: specRoot, Fix: true}); err != nil {
			t.Fatalf("lint --fix: %v", err)
		}
	}
	vs, err := lint.Lint(lint.Options{SpecRoot: specRoot})
	if err != nil {
		t.Fatalf("lint: %v", err)
	}
	for _, v := range vs {
		if v.Severity == "error" {
			t.Fatalf("fixture not lint-clean: %s:%d [%s] %s", v.File, v.Line, v.Rule, v.Message)
		}
	}
}

// lcFixOnly runs `spec lint --fix` (index sync) without requiring a clean
// tree: for unchecked templates whose status lint rejects where it sits.
func lcFixOnly(t *testing.T, root string) {
	t.Helper()
	migrateTree(t, root)
	if _, err := lint.Lint(lint.Options{SpecRoot: filepath.Join(root, "spec"), Fix: true}); err != nil {
		t.Fatalf("lint --fix: %v", err)
	}
}

// lcPatch replaces old with new in root/rel exactly once, failing when old is
// absent so a template change cannot silently stage the wrong status.
func lcPatch(t *testing.T, root, rel, old, new string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	if !strings.Contains(string(raw), old) {
		t.Fatalf("%s does not contain %q", rel, old)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(raw), old, new, 1)), 0o644); err != nil {
		t.Fatalf("write %s: %v", rel, err)
	}
}

// lcSetStatus rewrites an artifact's status wherever it is stored (the body
// **Status:** line and/or the frontmatter status key) to status.
func lcSetStatus(t *testing.T, root, rel, status string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	lines := strings.Split(string(raw), "\n")
	inFM, bodySet, fmSet := false, false, false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if i == 0 && trimmed == "---" {
			inFM = true
			continue
		}
		if inFM {
			if trimmed == "---" {
				inFM = false
				continue
			}
			if !fmSet && strings.HasPrefix(trimmed, "status:") {
				lines[i] = "status: " + status
				fmSet = true
			}
			continue
		}
		if !bodySet && strings.HasPrefix(trimmed, "**Status:**") {
			lines[i] = "**Status:** " + status
			bodySet = true
		}
	}
	if !bodySet && !fmSet {
		t.Fatalf("%s has no status to set", rel)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		t.Fatalf("write %s: %v", rel, err)
	}
}

// lcStatusOf reads an artifact's status: the body **Status:** line when there
// is one (surface "body"), else the frontmatter status key ("frontmatter").
func lcStatusOf(content []byte) (status, surface string) {
	body, fm := lcStatusFields(content)
	if body != "" {
		return body, "body"
	}
	if fm != "" {
		return fm, "frontmatter"
	}
	return "", ""
}

// lcStatusFields returns the body `**Status:**` and the frontmatter `status:`
// values separately; either may be empty.
func lcStatusFields(content []byte) (body, fm string) {
	lines := strings.Split(string(content), "\n")
	inFM := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if i == 0 && trimmed == "---" {
			inFM = true
			continue
		}
		if inFM {
			if trimmed == "---" {
				inFM = false
			} else if fm == "" && strings.HasPrefix(trimmed, "status:") {
				fm = strings.TrimSpace(strings.TrimPrefix(trimmed, "status:"))
			}
			continue
		}
		if body == "" && strings.HasPrefix(trimmed, "**Status:**") {
			body = strings.TrimSpace(strings.TrimPrefix(trimmed, "**Status:**"))
		}
	}
	return body, fm
}

// lcFrontmatter returns the frontmatter's top-level key: value pairs.
func lcFrontmatter(content []byte) map[string]string {
	out := map[string]string{}
	lines := strings.Split(string(content), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return out
	}
	for _, line := range lines[1:] {
		if strings.TrimSpace(line) == "---" {
			break
		}
		if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") || strings.HasPrefix(line, "-") {
			continue
		}
		if k, v, ok := strings.Cut(line, ":"); ok {
			out[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return out
}

// lcCopyTree copies src to dst (dst must not exist), keeping file modes and
// symlinks.
func lcCopyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		target := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			return os.MkdirAll(target, info.Mode().Perm()|0o700)
		case info.Mode()&fs.ModeSymlink != 0:
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(link, target)
		default:
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			return os.WriteFile(target, b, info.Mode().Perm()|0o200)
		}
	})
}

// lcSnapshot maps every file below root (except .git) to its bytes.
func lcSnapshot(t *testing.T, root string) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if lcIsLockIdentity(rel) {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		out[rel] = b
		return nil
	})
	if err != nil {
		t.Fatalf("snapshot %s: %v", root, err)
	}
	return out
}

// lcIsLockIdentity reports whether rel is a lifecycle lock identity file:
// the stable project lock `.specscore-lifecycle.lock`, retained by design after
// a clean release, and `.<name>.lifecycle-transaction.lock` leftovers. Both
// are git-ignored (pkg/config/gitignore.go) and carry no content, so they are
// not writes for the comparison or the no-write-on-refusal property.
func lcIsLockIdentity(rel string) bool {
	base := pathBase(rel)
	return base == ".specscore-lifecycle.lock" || (strings.HasPrefix(base, ".") && strings.HasSuffix(base, ".lifecycle-transaction.lock"))
}

// lcChanged lists the paths that differ between two snapshots, sorted.
func lcChanged(before, after map[string][]byte) []string {
	var out []string
	for p, b := range before {
		if a, ok := after[p]; !ok || !bytes.Equal(a, b) {
			out = append(out, p)
		}
	}
	for p := range after {
		if _, ok := before[p]; !ok {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// lcExec runs args through the real root command with the same exit-code
// mapping the binary applies (mapExecuteError, as executeWithPanicRecovery
// does), minus telemetry and fang's error rendering. It returns the exit code
// Fatal would choose and the captured output.
func lcExec(args []string) (code int, stdout, stderr string) {
	root, _ := newRootCommand()
	root.PersistentPreRun = nil
	root.InitDefaultCompletionCmd()
	rejectUnknownSubcommands(root)
	var out, errb bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errb)
	root.SetArgs(args)
	err := mapExecuteError(root, root.Execute())
	if err == nil {
		return 0, out.String(), errb.String()
	}
	errb.WriteString(err.Error())
	var ec interface{ ExitCode() int }
	if errors.As(err, &ec) {
		return ec.ExitCode(), out.String(), errb.String()
	}
	return 1, out.String(), errb.String()
}

// lcObs is what one production run did.
type lcObs struct {
	Exit           int
	Stdout, Stderr string
	SuccessFrom    string // from the `<id>: <from> → <to>` line, "" when absent
	SuccessTo      string
	Status         string // status on disk afterwards
	Surface        string
	Effects        []string // canonical effect strings, compared as a set
	TaskFields     []string // canonical task-field effects, in file order
	Indexes        []string // README.md files the run changed
	Other          []string // other changed files below spec/ or tasks/ the effects do not explain
	TreeChanged    bool     // anything outside .git changed
	Changed        []string // every changed path
	ArtifactMissed bool     // the artifact vanished and no relocated copy was found
	StatusSplit    bool     // body and frontmatter status both present and different
	StatusLost     bool     // a status field (body or frontmatter) present before is gone
	NoteGlued      bool     // a new Resolution paragraph runs straight into the footer line (F-31)
	OtherEdits     []string // per Other file: "path|-old|+new" for a one-line edit, else a summary
	OwnerIndex     string   // the index README that lists the artifact where it now lives
	OwnerRow       bool     // OwnerIndex has the artifact's link with its new status in the status field
}

// lcArgs renders a case's flags as CLI arguments, in a fixed order.
func lcArgs(fx lcFixture, c lcCase, root string) []string {
	args := []string{lcVerb[fx.Kind], "change-status", fx.ID, "--to", c.To, "--project", root}
	add := func(flag string, v *string) {
		if v != nil {
			args = append(args, "--"+flag, *v)
		}
	}
	add("note", c.Note)
	add("successor", c.Successor)
	add("evidence", c.Evidence)
	add("repo", c.Repo)
	add("commit", c.Commit)
	add("branch", c.Branch)
	add("severity", c.Severity)
	add("reason", c.Reason)
	add("notes", c.Notes)
	return args
}

// lcRunOn runs one case on an existing work tree (no reset) and observes it.
func lcRunOn(t *testing.T, fx lcFixture, c lcCase, work, artifact string) lcObs {
	t.Helper()
	before := lcSnapshot(t, work)
	old, _ := os.Getwd()
	if err := os.Chdir(work); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	code, stdout, stderr := lcExec(lcArgs(fx, c, work))
	_ = os.Chdir(old)
	after := lcSnapshot(t, work)
	return lcObserve(fx, artifact, before, after, code, stdout, stderr)
}

// lcRun resets work to the fixture's template, runs one case and observes it.
func lcRun(t *testing.T, fx lcFixture, c lcCase, work string) lcObs {
	t.Helper()
	if err := os.RemoveAll(work); err != nil {
		t.Fatalf("reset %s: %v", work, err)
	}
	if err := lcCopyTree(fx.Dir, work); err != nil {
		t.Fatalf("copy %s: %v", fx.Dir, err)
	}
	return lcRunOn(t, fx, c, work, fx.Artifact)
}

var (
	lcTaskFieldPrefixes = []string{"**Implemented-by:**", "**Note:**", "**Evidence:**"}
	lcSupersededPrefix  = "**Superseded By:**"
)

// lcObserve derives effects from the tree diff. The vocabulary is the
// protocol's (formal/README.md, "Effects"); a change it cannot explain lands
// in Other, which the comparison reports.
func lcObserve(fx lcFixture, artifact string, before, after map[string][]byte, code int, stdout, stderr string) lcObs {
	o := lcObs{Exit: code, Stdout: stdout, Stderr: stderr}
	changed := lcChanged(before, after)
	o.TreeChanged = len(changed) > 0
	o.Changed = changed
	if line := strings.TrimSpace(stdout); line != "" {
		if rest, ok := strings.CutPrefix(line, fx.ID+": "); ok {
			if from, to, ok := strings.Cut(rest, " → "); ok {
				o.SuccessFrom, o.SuccessTo = from, to
			}
		}
	}
	// Where is the artifact now?
	now := artifact
	if _, ok := after[artifact]; !ok {
		now = ""
		base := pathBase(artifact)
		for _, p := range changed {
			if _, existed := before[p]; !existed && pathBase(p) == base && p != artifact {
				if _, ok := after[p]; ok {
					now = p
					break
				}
			}
		}
		if now == "" {
			o.ArtifactMissed = true
		} else {
			o.Effects = append(o.Effects, "relocate|"+pathDir(now)+"/")
		}
	}
	cur := before[artifact]
	if now != "" {
		cur = after[now]
	}
	o.Status, o.Surface = lcStatusOf(cur)
	b, f := lcStatusFields(cur)
	if b != "" && f != "" && b != f {
		o.StatusSplit = true
	}
	if b0, f0 := lcStatusFields(before[artifact]); (b0 != "" && b == "") || (f0 != "" && f == "") {
		o.StatusLost = true
	}
	explained := map[string]bool{artifact: true, now: true}
	if now != "" && !bytes.Equal(before[artifact], after[now]) {
		prev, next := before[artifact], after[now]
		prevStatus, _ := lcStatusOf(prev)
		if prevStatus != o.Status {
			o.Effects = append(o.Effects, "status-rewrite|"+o.Surface+"|"+o.SuccessFrom+"|"+o.Status)
		}
		fmBefore, fmAfter := lcFrontmatter(prev), lcFrontmatter(next)
		for k, v := range fmAfter {
			if k == "status" {
				continue
			}
			if old, ok := fmBefore[k]; !ok || old != v {
				o.Effects = append(o.Effects, "set-frontmatter|"+k+"|"+v)
			}
		}
		prevLines := lineSet(prev)
		for _, line := range strings.Split(string(next), "\n") {
			trimmed := strings.TrimSpace(line)
			if prevLines[trimmed] {
				continue
			}
			if strings.HasPrefix(trimmed, lcSupersededPrefix) {
				o.Effects = append(o.Effects, "superseded-by|"+strings.TrimSpace(strings.TrimPrefix(trimmed, lcSupersededPrefix)))
			}
			for _, p := range lcTaskFieldPrefixes {
				if strings.HasPrefix(trimmed, p) {
					field := strings.TrimSuffix(strings.TrimPrefix(p, "**"), ":**")
					o.TaskFields = append(o.TaskFields, "task-field|"+field+"|"+strings.TrimSpace(strings.TrimPrefix(trimmed, p)))
				}
			}
		}
		o.NoteGlued = lcNoteGlued(next) && !lcNoteGlued(prev)
		if note, ok := lcResolution(next); ok {
			prevNote, had := lcResolution(prev)
			switch {
			case !had:
				o.Effects = append(o.Effects, "resolution-note|"+note)
			case prevNote != note:
				// A note on an artifact that already has a Resolution section is
				// appended to it as a new paragraph (optional-transition-note).
				o.Effects = append(o.Effects, "resolution-note|"+strings.TrimSpace(strings.TrimPrefix(note, prevNote)))
			}
		}
	}
	for _, p := range changed {
		if explained[p] {
			continue
		}
		switch {
		case pathBase(p) == "README.md":
			o.Indexes = append(o.Indexes, p)
		case strings.HasPrefix(p, "spec/") || strings.HasPrefix(p, "tasks/"):
			o.Other = append(o.Other, p)
			o.OtherEdits = append(o.OtherEdits, lcEditOf(p, before, after))
		}
	}
	if now != "" {
		o.OwnerIndex = lcOwnerIndex(now)
		o.OwnerRow = o.Status != "" && lcHasIndexRow(after[o.OwnerIndex], o.OwnerIndex, now, o.Status)
	}
	sort.Strings(o.Effects)
	return o
}

// lcResolution returns the text of the last `## Resolution` section, trimmed.
// Lesson correction-receipt lines are dropped: receipt hashing is outside the
// model (formal/README.md, "What the model does not cover"), and PILOT.md
// lists this normalization among the exclusions.
// lcEditOf summarizes how p changed: "p|-old|+new" when exactly one line was
// replaced, otherwise "p|created", "p|deleted" or "p|<n> lines".
func lcEditOf(p string, before, after map[string][]byte) string {
	b, hadB := before[p]
	a, hadA := after[p]
	switch {
	case !hadB:
		return p + "|created"
	case !hadA:
		return p + "|deleted"
	}
	bl, al := strings.Split(string(b), "\n"), strings.Split(string(a), "\n")
	if len(bl) == len(al) {
		var diff []int
		for i := range bl {
			if bl[i] != al[i] {
				diff = append(diff, i)
			}
		}
		if len(diff) == 1 {
			return p + "|-" + bl[diff[0]] + "|+" + al[diff[0]]
		}
	}
	return fmt.Sprintf("%s|%d->%d lines", p, len(bl), len(al))
}

// lcOwnerIndex is the index README that lists an artifact: the README beside
// the artifact file, or the parent directory's README when the artifact is
// itself a directory README (Plan, Feature, Lesson). A change-request Idea
// under a Feature's proposals/ is listed in the Ideas index.
func lcOwnerIndex(artifact string) string {
	if strings.Contains(artifact, "/proposals/") {
		return "spec/ideas/README.md"
	}
	dir := pathDir(artifact)
	if pathBase(artifact) == "README.md" {
		dir = pathDir(dir)
	}
	return dir + "/README.md"
}

// lcHasIndexRow reports whether the index at indexPath has an entry whose link
// targets exactly the artifact and whose status field carries status: in a
// table, the cell under the `Status` header; in an archive list item
// (`- date — [id](link) — Status — note`), the field after the link.
func lcHasIndexRow(content []byte, indexPath, artifact, status string) bool {
	rel, err := filepath.Rel(filepath.FromSlash(pathDir(indexPath)), filepath.FromSlash(artifact))
	if err != nil {
		return false
	}
	link := "](" + filepath.ToSlash(rel) + ")"
	statusCol := -1
	for _, line := range strings.Split(string(content), "\n") {
		t := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(t, "|"):
			cells := strings.Split(strings.Trim(t, "|"), "|")
			if !strings.Contains(t, link) {
				for i, c := range cells {
					if strings.TrimSpace(c) == "Status" {
						statusCol = i
					}
				}
				continue
			}
			if statusCol >= 0 && statusCol < len(cells) && strings.TrimSpace(cells[statusCol]) == status {
				return true
			}
		case strings.HasPrefix(t, "- ") && strings.Contains(t, link):
			fields := strings.Split(strings.TrimPrefix(t, "- "), " — ")
			for i, fld := range fields {
				if strings.Contains(fld, link) && i+1 < len(fields) && strings.TrimSpace(fields[i+1]) == status {
					return true
				}
			}
		}
	}
	return false
}

// lcNoteGlued reports whether the `## Resolution` section's last line of text
// is immediately followed by the footer line, with no blank line between
// (F-31): Markdown then renders the footer as part of the note's paragraph.
func lcNoteGlued(content []byte) bool {
	lines := strings.Split(string(content), "\n")
	in := false
	for i, line := range lines {
		t := strings.TrimSpace(line)
		if t == "## Resolution" {
			in = true
			continue
		}
		if in && strings.HasPrefix(t, "*This document follows") {
			return i > 0 && strings.TrimSpace(lines[i-1]) != ""
		}
		if in && strings.HasPrefix(t, "## ") {
			in = false
		}
	}
	return false
}

func lcResolution(content []byte) (string, bool) {
	lines := strings.Split(string(content), "\n")
	start := -1
	for i, line := range lines {
		if strings.TrimSpace(line) == "## Resolution" {
			start = i
		}
	}
	if start < 0 {
		return "", false
	}
	var body []string
	for _, line := range lines[start+1:] {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "## ") || trimmed == "---" || strings.HasPrefix(trimmed, "*This document follows") {
			break
		}
		if strings.HasPrefix(trimmed, lesson.CorrectionReceiptPrefix) {
			continue
		}
		body = append(body, line)
	}
	return strings.TrimSpace(strings.Join(body, "\n")), true
}

func lineSet(b []byte) map[string]bool {
	out := map[string]bool{}
	for _, line := range strings.Split(string(b), "\n") {
		out[strings.TrimSpace(line)] = true
	}
	return out
}

func pathBase(p string) string {
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}

func pathDir(p string) string {
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[:i]
	}
	return "."
}

// lcStage builds one template in a subtest (so the package's t.Fatalf-based
// staging helpers can be reused) and copies it out to base before the
// subtest's temporary directory is removed.
func lcStage(t *testing.T, base, name string, build func(st *testing.T) lcFixture) lcFixture {
	t.Helper()
	var fx lcFixture
	ok := t.Run("stage/"+name, func(st *testing.T) {
		fx = build(st)
		// Numbered: template names differing only in case ("Draft" and the
		// lowercase "draft" source) must not collide on a case-insensitive
		// file system.
		lcStageSeq++
		dst := filepath.Join(base, fmt.Sprintf("%03d-%s", lcStageSeq, strings.NewReplacer("/", "_", " ", "_").Replace(name)))
		if err := lcCopyTree(fx.Dir, dst); err != nil {
			st.Fatalf("copy template: %v", err)
		}
		fx.Dir = dst
		raw, err := os.ReadFile(filepath.Join(dst, filepath.FromSlash(fx.Artifact)))
		if err != nil {
			st.Fatalf("read staged artifact: %v", err)
		}
		fx.From, _ = lcStatusOf(raw)
	})
	if !ok {
		t.FailNow()
	}
	return fx
}

// lcStageSeq numbers template directories.
var lcStageSeq int

// lcIsolate points HOME and the telemetry switches at throwaway values, as
// runCLIExit does, so no host configuration reaches the commands under test.
func lcIsolate(t *testing.T) {
	t.Helper()
	t.Setenv("DO_NOT_TRACK", "1")
	t.Setenv("SPECSCORE_TELEMETRY", "0")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	old, _ := os.Getwd()
	t.Cleanup(func() { _ = os.Chdir(old) })
}

// --- per-kind templates ------------------------------------------------------

// lcCrossRepoRef is a `**Promotes To:**` value naming a Feature in another
// repository (pkg/idea.IsCrossRepoRef).
const lcCrossRepoRef = "[remote](https://github.com/example/elsewhere/blob/main/spec/features/remote/README.md)"

func lcIdeaFixture(t *testing.T, base, shape, status, ideaType, promotes string, featureStatus string, checked bool) lcFixture {
	return lcStage(t, base, "idea-"+shape, func(st *testing.T) lcFixture {
		fx := lcFixture{Kind: "idea", Shape: shape, ID: "lc-idea", Checked: checked,
			State: lcState{IdeaType: ideaType, PromotesTo: promotes}}
		switch ideaType {
		case "change-request":
			root := setupSpecRootWithFeature(st, "auth")
			withCwd(st, root)
			authBody := "# Feature: Auth\n\n**Status:** Approved\n**Source Ideas:** —\n\n## Summary\n\nPlaceholder.\n\n" +
				"## Open Questions\n\nNone at this time.\n\n---\n*This document follows the https://specscore.org/feature-specification*\n"
			if err := os.WriteFile(filepath.Join(root, "spec", "features", "auth", "README.md"), []byte(authBody), 0o644); err != nil {
				st.Fatal(err)
			}
			if _, _, err := runIdea(st, "new", "lc-idea", "--type", "change-request", "--targets", "auth", "--title", "LC Idea", "--owner", "tester"); err != nil {
				st.Fatalf("idea new change-request: %v", err)
			}
			fx.Dir, fx.Artifact = root, "spec/features/auth/proposals/lc-idea.md"
		default:
			fx.Dir = stageActiveIdea(st, "lc-idea", "Draft", "")
			fx.Artifact = "spec/ideas/lc-idea.md"
		}
		switch promotes {
		case "cross-repo":
			lcPatch(st, fx.Dir, fx.Artifact, "**Promotes To:** —", "**Promotes To:** "+lcCrossRepoRef)
		case "local":
			fx.State.FeatureStatuses = []string{featureStatus}
			dir := filepath.Join(fx.Dir, "spec", "features", "lc-feature")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				st.Fatal(err)
			}
			body := "# Feature: LC Feature\n\n**Status:** " + featureStatus + "\n**Source Ideas:** lc-idea\n\n## Summary\n\nPlaceholder.\n\n" +
				"## Open Questions\n\nNone at this time.\n\n---\n*This document follows the https://specscore.org/feature-specification*\n"
			if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte(body), 0o644); err != nil {
				st.Fatal(err)
			}
			lcPatch(st, fx.Dir, fx.Artifact, "**Promotes To:** —", "**Promotes To:** lc-feature")
		}
		lcSetStatus(st, fx.Dir, fx.Artifact, status)
		if checked {
			lcRelint(st, fx.Dir)
		}
		return fx
	})
}

func lcFeatureFixture(t *testing.T, base, status string, checked bool) lcFixture {
	return lcStage(t, base, "feature-"+status, func(st *testing.T) lcFixture {
		root := setupFeatureSpec(st, "Draft")
		fx := lcFixture{Kind: "feature", Shape: status, ID: "auth", Dir: root, Artifact: "spec/features/auth/README.md", Checked: checked}
		lcSetStatus(st, root, fx.Artifact, status)
		if checked {
			lcRelint(st, root)
		}
		return fx
	})
}

// lcPlanTaskFor is the single task status whose rollup derives each execution
// band status (plan#req:status-rollup).
var lcPlanTaskFor = map[string]string{"Executing": "in_progress", "Blocked": "blocked", "Implemented": "complete", "Failed": "failed"}

func lcPlanFixture(t *testing.T, base, status string, checked bool) lcFixture {
	return lcStage(t, base, "plan-"+status, func(st *testing.T) lcFixture {
		var root string
		if task, ok := lcPlanTaskFor[status]; ok {
			root = stageReconcilablePlan(st, "lc-plan", status, task)
		} else {
			root = stagePlan(st, "lc-plan", "Draft")
		}
		if _, _, err := runPlan(st, "new", "lc-plan-next", "--owner", "tester"); err != nil {
			st.Fatalf("plan new successor: %v", err)
		}
		fx := lcFixture{Kind: "plan", Shape: status, ID: "lc-plan", Dir: root, Artifact: "spec/plans/lc-plan/README.md",
			Successor: "lc-plan-next", Checked: checked}
		lcSetStatus(st, root, fx.Artifact, status)
		if checked {
			lcRelint(st, root)
		} else {
			lcFixOnly(st, root)
		}
		return fx
	})
}

func lcDecisionFixture(t *testing.T, base, status string, checked bool) lcFixture {
	return lcDecisionFixtureIn(t, base, status, checked, false)
}

// lcDecisionFixtureIn optionally commits the staged tree to a fresh git
// repository, so lint rules that compare against HEAD (Decision immutability)
// see both Decisions as committed (F-35).
func lcDecisionFixtureIn(t *testing.T, base, status string, checked, committed bool) lcFixture {
	name := "decision-" + status
	if committed {
		name += "-committed"
	}
	return lcStage(t, base, name, func(st *testing.T) lcFixture {
		root := stageDecisionCLIRoot(st)
		slug := stageDecisionInto(st, root, "lc-dec", "Draft")
		next := stageDecisionInto(st, root, "lc-next", "Approved")
		fx := lcFixture{Kind: "decision", Shape: status, ID: slug, Dir: root, Artifact: "spec/decisions/" + slug + ".md",
			Successor: next, Checked: checked}
		lcSetStatus(st, root, fx.Artifact, status)
		if checked {
			lcRelint(st, root)
		}
		if committed {
			fx.Shape += "-committed"
			lcGitCommitAll(st, root)
		}
		return fx
	})
}

// lcPlanCoordinatedFixture is an Approved Plan that declares a
// **Coordination:** branch. The staged tree is not a checkout of that branch,
// so the plan verb refuses with Conflict (1) before any transition logic
// (plan#coordination-branch). The model has no coordination input.
func lcPlanCoordinatedFixture(t *testing.T, base string) lcFixture {
	return lcStage(t, base, "plan-Approved-coordinated", func(st *testing.T) lcFixture {
		root := stagePlan(st, "lc-plan", "Draft")
		if _, _, err := runPlan(st, "new", "lc-plan-next", "--owner", "tester"); err != nil {
			st.Fatalf("plan new successor: %v", err)
		}
		fx := lcFixture{Kind: "plan", Shape: "Approved-coordinated", ID: "lc-plan", Dir: root,
			Artifact: "spec/plans/lc-plan/README.md", Successor: "lc-plan-next", Checked: true}
		lcSetStatus(st, root, fx.Artifact, "Approved")
		raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(fx.Artifact)))
		if err != nil {
			st.Fatal(err)
		}
		body := strings.Replace(string(raw), "**Status:** Approved\n", "**Status:** Approved\n**Coordination:** example/elsewhere@plans\n", 1)
		if body == string(raw) {
			st.Fatal("plan fixture: no **Status:** line to anchor **Coordination:**")
		}
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(fx.Artifact)), []byte(body), 0o644); err != nil {
			st.Fatal(err)
		}
		lcRelint(st, root)
		return fx
	})
}

// lcGitCommitAll makes root a git repository with everything committed.
func lcGitCommitAll(t *testing.T, root string) {
	t.Helper()
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"add", "-A"},
		{"-c", "user.name=lc", "-c", "user.email=lc@example.invalid", "-c", "commit.gpgsign=false", "commit", "-q", "-m", "fixture"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_SYSTEM="+os.DevNull)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

func lcSeedFixture(t *testing.T, base, status string, checked bool) lcFixture {
	return lcStage(t, base, "seed-"+status, func(st *testing.T) lcFixture {
		root := stageQueuedSeed(st, "lc-seed")
		fx := lcFixture{Kind: "seed", Shape: status, ID: "lc-seed", Dir: root, Artifact: "spec/ideas/seeds/lc-seed.md", Checked: checked}
		lcSetStatus(st, root, fx.Artifact, status)
		if checked {
			lcRelint(st, root)
		}
		return fx
	})
}

func lcTaskFixture(t *testing.T, base, status string) lcFixture {
	return lcStage(t, base, "task-"+status, func(st *testing.T) lcFixture {
		root, _ := stageTaskWithStatus(st, "lc-task", status)
		return lcFixture{Kind: "task", Shape: status, ID: "lc-task", Dir: root, Artifact: "tasks/lc-task/README.md", Checked: true}
	})
}

func lcIssueFixture(t *testing.T, base, status, severity string) lcFixture {
	name := "issue-" + status + "-sev-" + severity
	if severity == "" {
		name = "issue-" + status + "-sev-absent"
	}
	return lcStage(t, base, name, func(st *testing.T) lcFixture {
		root := setupIssueSpecRoot(st)
		specReadme := "# Specifications\n\n## Contents\n\n- [features](features/README.md)\n\n## Open Questions\n\nNone at this time.\n"
		if err := os.WriteFile(filepath.Join(root, "spec", "README.md"), []byte(specReadme), 0o644); err != nil {
			st.Fatal(err)
		}
		path := writeIssueFixture(st, root, "lc-issue", status, severity, "")
		raw, err := os.ReadFile(path)
		if err != nil {
			st.Fatal(err)
		}
		if status == "rejected" {
			raw = []byte(strings.Replace(string(raw), "status: rejected\n", "status: rejected\nrejection_reason: duplicate\n", 1))
		}
		body := string(raw) + "\n## Description\n\nSomething breaks.\n\n## Steps to Reproduce\n\n1. Run it.\n\n## Expected vs Actual\n\nExpected success; got failure.\n"
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			st.Fatal(err)
		}
		// Past `open`, lint requires a severity (I-005): without one the
		// template is unchecked and exercises the refusal path.
		checked := status == "open" || (status != "Open" && severity != "" && severity != "unset")
		if checked {
			lcRelint(st, root)
		} else {
			lcFixOnly(st, root)
		}
		fx := lcFixture{Kind: "issue", Shape: strings.TrimPrefix(name, "issue-"), ID: "lc-issue", Dir: root,
			Artifact: "spec/issues/lc-issue.md", Checked: checked}
		if severity != "" {
			fx.State.CurrentSeverity = lcStr(severity)
		}
		return fx
	})
}

// lcLessonFixture stages a Lesson. variant "plain" is stageLesson's (its
// Control names a mechanism and its receipt was never disproved);
// "free-text-control" replaces the Control with prose that fails L-010;
// "disproved" demotes the Lesson once (recording its receipt) so a
// re-enforcement with the unchanged receipt is disproved.
func lcLessonFixture(t *testing.T, base, status, variant string) lcFixture {
	return lcStage(t, base, "lesson-"+status+"-"+variant, func(st *testing.T) lcFixture {
		var root string
		slug := "kinder-fake"
		state := lcState{ReceiptDisproved: lcBool(false), ControlNamesMechanism: lcBool(true)}
		checked := true
		switch variant {
		case "disproved":
			root, _ = demoteForReceiptTest(st, status)
			state.ReceiptDisproved = lcBool(true)
		default:
			root = stageLesson(st, slug, status)
		}
		if _, _, err := runLesson(st, "new", "lc-next", "--owner", "tester"); err != nil {
			st.Fatalf("lesson new successor: %v", err)
		}
		lcRelint(st, root)
		artifact := "spec/lessons/" + slug + "/README.md"
		if variant == "free-text-control" {
			path := filepath.Join(root, filepath.FromSlash(artifact))
			raw, err := os.ReadFile(path)
			if err != nil {
				st.Fatal(err)
			}
			var b strings.Builder
			for _, line := range strings.SplitAfter(string(raw), "\n") {
				if strings.HasPrefix(line, "**Control:**") {
					line = "**Control:** reviewers watch for it\n"
				}
				b.WriteString(line)
			}
			if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
				st.Fatal(err)
			}
			state.ControlNamesMechanism = lcBool(false)
			checked = false
		}
		return lcFixture{Kind: "lesson", Shape: status + "-" + variant, ID: slug, Dir: root, Artifact: artifact,
			Successor: "lc-next", State: state, Checked: checked}
	})
}

// lcInitialStatus runs a kind's `new` verb in a fresh project and returns the
// status it wrote: production's initial status, for the table comparison.
func lcInitialStatus(t *testing.T, kind string) string {
	t.Helper()
	var status string
	t.Run("initial/"+kind, func(st *testing.T) {
		var path string
		switch kind {
		case "idea":
			root := setupSpecRoot(st)
			withCwd(st, root)
			if _, _, err := runIdea(st, "new", "lc-new", "--owner", "tester"); err != nil {
				st.Fatal(err)
			}
			path = filepath.Join(root, "spec", "ideas", "lc-new.md")
		case "feature":
			root := setupSpecRoot(st)
			withCwd(st, root)
			if _, se, err := lcRunGroup(st, root, "feature", "new", "--title=LC New"); err != nil {
				st.Fatalf("feature new: %v %s", err, se)
			}
			path = filepath.Join(root, "spec", "features", "lc-new", "README.md")
		case "plan":
			root := setupSpecRoot(st)
			withCwd(st, root)
			if _, _, err := runPlan(st, "new", "lc-new", "--owner", "tester"); err != nil {
				st.Fatal(err)
			}
			path = filepath.Join(root, "spec", "plans", "lc-new", "README.md")
		case "decision":
			root := stageDecisionCLIRoot(st)
			slug := stageDecisionInto(st, root, "lc-new", "Draft")
			// stageDecisionInto patched Draft→Draft: the scaffold's value.
			path = filepath.Join(root, "spec", "decisions", slug+".md")
		case "seed":
			root := setupSpecRoot(st)
			withCwd(st, root)
			if _, _, err := runSidekick(st, "new", "LC new", "--slug", "lc-new"); err != nil {
				st.Fatal(err)
			}
			path = filepath.Join(root, "spec", "ideas", "seeds", "lc-new.md")
		case "task":
			root := setupTaskProjectForNew(st)
			withCwd(st, root)
			if _, se, err := lcRunGroup(st, root, "task", "new", "--task=lc-new", "--title=LC New"); err != nil {
				st.Fatalf("task new: %v %s", err, se)
			}
			path = filepath.Join(root, "tasks", "lc-new", "README.md")
		case "issue":
			root := setupIssueSpecRoot(st)
			withCwd(st, root)
			if _, se, err := lcRunGroup(st, root, "issue", "new", "lc-new"); err != nil {
				st.Fatalf("issue new: %v %s", err, se)
			}
			path = filepath.Join(root, "spec", "issues", "lc-new.md")
		case "lesson":
			root := setupSpecRoot(st)
			withCwd(st, root)
			if _, _, err := runLesson(st, "new", "lc-new", "--owner", "tester"); err != nil {
				st.Fatal(err)
			}
			path = filepath.Join(root, "spec", "lessons", "lc-new", "README.md")
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			st.Fatalf("read new %s: %v", kind, err)
		}
		status, _ = lcStatusOf(raw)
	})
	return status
}

// lcRunGroup runs a command through the root command and returns its output.
func lcRunGroup(t *testing.T, root string, args ...string) (string, string, error) {
	t.Helper()
	code, out, errOut := lcExec(args)
	if code != 0 {
		return out, errOut, fmt.Errorf("exit %d", code)
	}
	return out, errOut, nil
}
