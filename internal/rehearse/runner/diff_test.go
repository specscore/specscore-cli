package runner

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseCompareRange(t *testing.T) {
	b, p, err := ParseCompareRange("v0.1.0..v0.2.0")
	if err != nil || b != "v0.1.0" || p != "v0.2.0" {
		t.Fatalf("got (%q, %q, %v)", b, p, err)
	}

	for _, bad := range []string{"", "main", "..main", "main..", "a...b", "a ..b", "a..b c", "a..b..c"} {
		if _, _, err := ParseCompareRange(bad); err == nil {
			t.Errorf("ParseCompareRange(%q) succeeded, want error", bad)
		}
	}
}

func TestCompare_FailClosedPreconditions(t *testing.T) {
	t.Run("outside git repo", func(t *testing.T) {
		stubExecCommand(t, "", false)
		rep := Compare(CompareOptions{RepoDir: t.TempDir(), BaselineRef: "a", ProposedRef: "b"})
		if rep.Verdict != DiffVerdictInconclusive || !rep.HasFailure() {
			t.Fatalf("got %+v, want inconclusive", rep)
		}
	})

	t.Run("strict dirty worktree", func(t *testing.T) {
		stubExecCommand(t, "abc123", true)
		rep := Compare(CompareOptions{RepoDir: t.TempDir(), BaselineRef: "a", ProposedRef: "b", Strict: true})
		if rep.Verdict != DiffVerdictInconclusive || !strings.Contains(rep.Detail, "dirty git worktree") {
			t.Fatalf("got %+v, want dirty worktree inconclusive", rep)
		}
	})

	t.Run("missing baseline ref", func(t *testing.T) {
		restore := ExecCommandFn
		ExecCommandFn = func(dir, name string, args ...string) ([]byte, error) {
			if args[0] == "rev-parse" && args[1] == "--show-toplevel" {
				return []byte(dir + "\n"), nil
			}
			return nil, errors.New("unknown revision")
		}
		t.Cleanup(func() { ExecCommandFn = restore })

		rep := Compare(CompareOptions{RepoDir: t.TempDir(), BaselineRef: "missing", ProposedRef: "HEAD"})
		if rep.Verdict != DiffVerdictInconclusive || !strings.Contains(rep.Detail, "baseline ref") {
			t.Fatalf("got %+v, want baseline inconclusive", rep)
		}
	})

	t.Run("missing proposed ref and blank sha", func(t *testing.T) {
		restore := ExecCommandFn
		ExecCommandFn = func(dir, name string, args ...string) ([]byte, error) {
			if args[0] == "rev-parse" && args[1] == "--show-toplevel" {
				return []byte(dir + "\n"), nil
			}
			if args[0] == "rev-parse" && args[1] == "--verify" && strings.HasPrefix(args[2], "base") {
				return []byte("1111111111111111111111111111111111111111\n"), nil
			}
			return []byte("   \n"), nil
		}
		t.Cleanup(func() { ExecCommandFn = restore })

		rep := Compare(CompareOptions{RepoDir: t.TempDir(), BaselineRef: "base", ProposedRef: "prop"})
		if rep.Verdict != DiffVerdictInconclusive || !strings.Contains(rep.Detail, "proposed ref") {
			t.Fatalf("got %+v, want proposed inconclusive", rep)
		}
	})

	t.Run("worktree checkout failures", func(t *testing.T) {
		restore := ExecCommandFn
		ExecCommandFn = func(dir, name string, args ...string) ([]byte, error) {
			if args[0] == "rev-parse" && args[1] == "--show-toplevel" {
				return []byte(dir + "\n"), nil
			}
			if args[0] == "rev-parse" && args[1] == "--verify" {
				return []byte("1111111111111111111111111111111111111111\n"), nil
			}
			if args[0] == "worktree" && args[1] == "add" && strings.Contains(args[3], "base") {
				return nil, errors.New("worktree add base fail")
			}
			return []byte(""), nil
		}
		t.Cleanup(func() { ExecCommandFn = restore })

		rep := Compare(CompareOptions{RepoDir: t.TempDir(), BaselineRef: "base", ProposedRef: "prop"})
		if rep.Verdict != DiffVerdictInconclusive || !strings.Contains(rep.Detail, "checking out baseline") {
			t.Fatalf("got %+v, want baseline checkout error", rep)
		}

		// Proposed worktree mkdir fail.
		calls := 0
		swap(t, &mkdirTempFn, func(dir, prefix string) (string, error) {
			calls++
			if calls == 2 {
				return "", errors.New("tmp prop fail")
			}
			return os.MkdirTemp(dir, prefix)
		})
		ExecCommandFn = func(dir, name string, args ...string) ([]byte, error) {
			if args[0] == "rev-parse" && args[1] == "--show-toplevel" {
				return []byte(dir + "\n"), nil
			}
			if args[0] == "rev-parse" && args[1] == "--verify" {
				return []byte("1111111111111111111111111111111111111111\n"), nil
			}
			return []byte(""), nil
		}
		rep = Compare(CompareOptions{RepoDir: t.TempDir(), BaselineRef: "base", ProposedRef: "prop"})
		if rep.Verdict != DiffVerdictInconclusive || !strings.Contains(rep.Detail, "checking out proposed") {
			t.Fatalf("got %+v, want proposed checkout error", rep)
		}
	})

	t.Run("runCheckoutFn errors in baseline and proposed", func(t *testing.T) {
		restore := ExecCommandFn
		ExecCommandFn = func(dir, name string, args ...string) ([]byte, error) {
			if args[0] == "rev-parse" && args[1] == "--show-toplevel" {
				return []byte(dir + "\n"), nil
			}
			if args[0] == "rev-parse" && args[1] == "--verify" {
				return []byte("1111111111111111111111111111111111111111\n"), nil
			}
			return []byte(""), nil
		}
		t.Cleanup(func() { ExecCommandFn = restore })

		runCalls := 0
		swap(t, &runCheckoutFn, func(checkoutDir, repoRoot, sha string, opts CompareOptions) (checkoutRunResult, error) {
			runCalls++
			if runCalls == 1 {
				return checkoutRunResult{}, errors.New("base run boom")
			}
			return checkoutRunResult{}, errors.New("prop run boom")
		})
		rep1 := Compare(CompareOptions{RepoDir: t.TempDir(), BaselineRef: "base", ProposedRef: "prop"})
		if rep1.Verdict != DiffVerdictInconclusive || !strings.Contains(rep1.Detail, "running baseline") {
			t.Fatalf("got %+v", rep1)
		}

		runCalls = 0
		swap(t, &runCheckoutFn, func(checkoutDir, repoRoot, sha string, opts CompareOptions) (checkoutRunResult, error) {
			runCalls++
			if runCalls == 2 {
				return checkoutRunResult{}, errors.New("prop run boom")
			}
			return checkoutRunResult{}, nil
		})
		rep2 := Compare(CompareOptions{RepoDir: t.TempDir(), BaselineRef: "base", ProposedRef: "prop"})
		if rep2.Verdict != DiffVerdictInconclusive || !strings.Contains(rep2.Detail, "running proposed") {
			t.Fatalf("got %+v", rep2)
		}
	})
}

func TestCompare_RealGitWorktreesEndToEnd(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	repo := t.TempDir()
	runGit := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}

	runGit("init")
	writeFile(t, filepath.Join(repo, "specscore.yaml"), "project:\n  title: DiffFixture\n")
	writeFile(t, filepath.Join(repo, "version.txt"), "baseline\n")
	scen := filepath.Join(repo, "spec", "features", "x", "_tests", "s.md")
	writeFile(t, scen, "**Verifies:** x#ac:one\n\n```bash\ntest -n \"${REHEARSE_REPO_ROOT:-}\"\ngrep -qx \"baseline\" \"$REHEARSE_REPO_ROOT/version.txt\"\necho \"v=1\" >> \"$REHEARSE_CAPTURES\"\n```\n")
	runGit("add", ".")
	runGit("commit", "-m", "baseline")
	baseSHA := runGit("rev-parse", "HEAD")

	// Zero regression commit.
	writeFile(t, filepath.Join(repo, "README.md"), "docs\n")
	runGit("add", ".")
	runGit("commit", "-m", "docs only")
	cleanSHA := runGit("rev-parse", "HEAD")

	rep := Compare(CompareOptions{
		RepoDir:     repo,
		BaselineRef: baseSHA,
		ProposedRef: cleanSHA,
		Strict:      true,
		Registry:    bashRegistry(),
	})
	if rep.Verdict != DiffVerdictZeroRegression || rep.HasFailure() || rep.Summary.ZeroRegression != 1 {
		t.Fatalf("zero regression check failed: %+v", rep)
	}

	// Non-strict compare with code regression verified via $REHEARSE_REPO_ROOT.
	writeFile(t, filepath.Join(repo, "version.txt"), "proposed-breaking\n")
	runGit("add", "version.txt")
	runGit("commit", "-m", "break version")
	codeRegSHA := runGit("rev-parse", "HEAD")

	repCodeReg := Compare(CompareOptions{
		RepoDir:     repo,
		BaselineRef: baseSHA,
		ProposedRef: codeRegSHA,
		Registry:    bashRegistry(),
	})
	if repCodeReg.Verdict != DiffVerdictSemanticRegression || !repCodeReg.HasFailure() ||
		len(repCodeReg.Entries) != 1 || repCodeReg.Entries[0].BaselineStatus != StatusPass || repCodeReg.Entries[0].ProposedStatus != StatusFail {
		t.Fatalf("expected baseline=pass vs proposed=fail regression via REHEARSE_REPO_ROOT, got %+v", repCodeReg)
	}

	// Regression commit WITH proposed-only **Expected-Diff:** * MUST NOT waive itself!
	writeFile(t, scen, "**Verifies:** x#ac:one\n**Expected-Diff:** *\n\n```bash\nexit 1\n```\n")
	runGit("add", scen)
	runGit("commit", "-m", "proposed self-waiver attempt")
	selfWaiveSHA := runGit("rev-parse", "HEAD")

	repSelfWaive := Compare(CompareOptions{
		RepoDir:     repo,
		BaselineRef: baseSHA,
		ProposedRef: selfWaiveSHA,
		Strict:      true,
		Registry:    bashRegistry(),
	})
	if repSelfWaive.Verdict != DiffVerdictSemanticRegression || !repSelfWaive.HasFailure() {
		t.Fatalf("expected B4b/B4c guard to reject proposed-only Expected-Diff self-waiver, got %+v", repSelfWaive)
	}

	// Regression commit (bag + exit status change).
	writeFile(t, scen, "**Verifies:** x#ac:one\n\n```bash\necho \"v=2\" >> \"$REHEARSE_CAPTURES\"\nexit 1\n```\n")
	runGit("add", ".")
	runGit("commit", "-m", "regressed")
	regSHA := runGit("rev-parse", "HEAD")

	repReg := Compare(CompareOptions{
		RepoDir:     repo,
		BaselineRef: baseSHA,
		ProposedRef: regSHA,
		Paths:       []string{scen},
		Strict:      true,
		Registry:    bashRegistry(),
	})
	if repReg.Verdict != DiffVerdictSemanticRegression || !repReg.HasFailure() {
		t.Fatalf("expected FAIL_SEMANTIC_REGRESSION, got %+v", repReg)
	}

	// Same regression with --expected-diff-ac yields declared_expected_diff.
	repExp := Compare(CompareOptions{
		RepoDir:         repo,
		BaselineRef:     baseSHA,
		ProposedRef:     regSHA,
		ExpectedDiffACs: []string{"x#ac:one"},
		Strict:          true,
		Registry:        bashRegistry(),
	})
	if repExp.Verdict != DiffVerdictDeclaredExpectedDiff || repExp.HasFailure() {
		t.Fatalf("expected declared_expected_diff, got %+v", repExp)
	}

	// Explicit path absent in checkout & impact filtering to empty.
	repAbsent := Compare(CompareOptions{
		RepoDir:     repo,
		BaselineRef: baseSHA,
		ProposedRef: cleanSHA,
		Paths:       []string{filepath.Join(repo, "does-not-exist.md")},
		Registry:    bashRegistry(),
	})
	if repAbsent.Verdict != DiffVerdictZeroRegression || repAbsent.Summary.Total != 0 {
		t.Fatalf("expected empty zero_regression, got %+v", repAbsent)
	}

	// Default discovery with non-matching impact filters to 0 files.
	repEmptyImpact := Compare(CompareOptions{
		RepoDir:     repo,
		BaselineRef: baseSHA,
		ProposedRef: cleanSHA,
		Impact:      &ChangeImpact{Target: "no/such/match"},
		Registry:    bashRegistry(),
	})
	if repEmptyImpact.Verdict != DiffVerdictZeroRegression || repEmptyImpact.Summary.Total != 0 {
		t.Fatalf("expected empty zero_regression for non-matching impact, got %+v", repEmptyImpact)
	}

	// Impact filtering with matching target.
	repImpact := Compare(CompareOptions{
		RepoDir:     repo,
		BaselineRef: baseSHA,
		ProposedRef: cleanSHA,
		Impact:      &ChangeImpact{Target: "x#ac:one"},
		Registry:    bashRegistry(),
	})
	if repImpact.Summary.Total != 1 || repImpact.Verdict != DiffVerdictZeroRegression {
		t.Fatalf("expected 1 filtered zero_regression, got %+v", repImpact)
	}
}

func TestEvaluateDiffEntries_AllVerdictMatrix(t *testing.T) {
	baseRes := checkoutRunResult{
		Reports: []ScenarioReport{
			{File: "a.md", Case: "c2", Status: StatusPass, Verifies: []string{"ac:1"}},
			{File: "a.md", Case: "c1", Status: StatusPass, Verifies: []string{"ac:2"}, Bag: map[string]string{"k": "v1"}, Steps: []StepReport{{Kind: "bash", Status: StatusPass, Output: "out1"}}},
			{File: "bag.md", Status: StatusPass, Verifies: []string{"ac:bag-exp", "ac:bag-reg"}, Bag: map[string]string{"k": "1"}},
			{File: "out.md", Status: StatusPass, Verifies: []string{"ac:out-exp", "ac:out-reg"}, Steps: []StepReport{{Kind: "bash", Status: StatusPass, Output: "a"}}},
			{File: "outlen.md", Status: StatusPass, Verifies: []string{"ac:outlen"}, Steps: []StepReport{{Kind: "bash", Status: StatusPass}}},
			{File: "removed.md", Status: StatusPass, Verifies: []string{"ac:rem-reg", "ac:rem-exp"}},
			{File: "bothfail.md", Status: StatusFail, Verifies: []string{"ac:bf-reg", "ac:bf-exp"}},
			{File: "improved.md", Status: StatusFail, Verifies: []string{"ac:imp"}},
			{File: "inc.md", Status: StatusInconclusive, Verifies: []string{"ac:inc"}},
		},
		ExpectedDiff: map[string][]string{
			"removed.md":  {"ac:rem-exp"},
			"bag.md":      {"ac:bag-exp"},
			"out.md":      {"ac:out-exp"},
			"bothfail.md": {"ac:bf-exp"},
		},
	}
	propRes := checkoutRunResult{
		Reports: []ScenarioReport{
			{File: "a.md", Case: "c2", Status: StatusPass, Verifies: []string{"ac:1"}},
			{File: "a.md", Case: "c1", Status: StatusPass, Verifies: []string{"ac:2"}, Bag: map[string]string{"k": "v1"}, Steps: []StepReport{{Kind: "bash", Status: StatusPass, Output: "out1"}}},
			{File: "bag.md", Status: StatusPass, Verifies: []string{"ac:bag-exp", "ac:bag-reg"}, Bag: map[string]string{"k": "2"}},
			{File: "out.md", Status: StatusPass, Verifies: []string{"ac:out-exp", "ac:out-reg"}, Steps: []StepReport{{Kind: "bash", Status: StatusPass, Output: "b"}}},
			{File: "outlen.md", Status: StatusPass, Verifies: []string{"ac:outlen"}, Steps: []StepReport{}},
			{File: "added_pass.md", Status: StatusPass},
			{File: "added_fail.md", Status: StatusFail, Verifies: []string{"ac:add-reg", "ac:add-exp"}},
			{File: "bothfail.md", Status: StatusFail, Verifies: []string{"ac:bf-reg", "ac:bf-exp"}},
			{File: "improved.md", Status: StatusPass, Verifies: []string{"ac:imp"}},
			{File: "inc.md", Status: StatusPass, Verifies: []string{"ac:inc"}},
		},
		ExpectedDiff: map[string][]string{
			// Attempted self-waiver in proposed branch MUST be ignored:
			"bag.md": {"ac:bag-reg"},
		},
	}

	entries := evaluateDiffEntries(baseRes, propRes, []string{"ac:add-exp"}, true)
	byAC := map[string]DiffEntry{}
	for _, e := range entries {
		key := e.File + "|" + e.ACID
		byAC[key] = e
	}

	wants := map[string]string{
		"a.md|ac:1":                DiffVerdictZeroRegression,
		"a.md|ac:2":                DiffVerdictZeroRegression,
		"bag.md|ac:bag-exp":        DiffVerdictDeclaredExpectedDiff,
		"bag.md|ac:bag-reg":        DiffVerdictSemanticRegression,
		"out.md|ac:out-exp":        DiffVerdictDeclaredExpectedDiff,
		"out.md|ac:out-reg":        DiffVerdictSemanticRegression,
		"outlen.md|ac:outlen":      DiffVerdictSemanticRegression,
		"removed.md|ac:rem-exp":    DiffVerdictDeclaredExpectedDiff,
		"removed.md|ac:rem-reg":    DiffVerdictSemanticRegression,
		"added_pass.md|":           DiffVerdictZeroRegression,
		"added_fail.md|ac:add-exp": DiffVerdictDeclaredExpectedDiff,
		"added_fail.md|ac:add-reg": DiffVerdictSemanticRegression,
		"bothfail.md|ac:bf-exp":    DiffVerdictDeclaredExpectedDiff,
		"bothfail.md|ac:bf-reg":    DiffVerdictSemanticRegression,
		"improved.md|ac:imp":       DiffVerdictSemanticRegression, // strict catches status delta
		"inc.md|ac:inc":            DiffVerdictInconclusive,
	}
	for k, want := range wants {
		if got := byAC[k].Verdict; got != want {
			t.Errorf("%s verdict = %q, want %q (entry=%+v)", k, got, want, byAC[k])
		}
	}

	// Non-strict allows fail -> pass improvement without regression.
	entriesLoose := evaluateDiffEntries(baseRes, propRes, nil, false)
	for _, e := range entriesLoose {
		if e.ACID == "ac:imp" && e.Verdict != DiffVerdictZeroRegression {
			t.Errorf("non-strict fail->pass verdict = %q, want zero_regression", e.Verdict)
		}
	}

	sum, overall := summarizeDiffEntries(entries)
	if overall != DiffVerdictSemanticRegression || sum.Inconclusive != 1 || sum.DeclaredExpectedDiff != 5 {
		t.Fatalf("summary=%+v overall=%q", sum, overall)
	}

	// Inconclusive-only overall verdict.
	_, incOverall := summarizeDiffEntries([]DiffEntry{{Verdict: DiffVerdictInconclusive}})
	if incOverall != DiffVerdictInconclusive {
		t.Errorf("overall = %q, want inconclusive", incOverall)
	}
}

func TestRunCheckoutScenarios_EdgeBranches(t *testing.T) {
	// Empty repo with no default scenarios returns empty result without error.
	res, err := runCheckoutScenarios(t.TempDir(), t.TempDir(), "abc", CompareOptions{Registry: bashRegistry()})
	if err != nil || len(res.Reports) != 0 {
		t.Fatalf("got (%+v, %v), want empty nil", res, err)
	}

	// Expected-Diff metadata is extracted into ExpectedDiff map.
	dir := t.TempDir()
	scen := filepath.Join(dir, "s.md")
	writeFile(t, scen, "**Verifies:** x#ac:1\n**Expected-Diff:** x#ac:1\n\n```bash\ntrue\n```\n")
	res, err = runCheckoutScenarios(dir, dir, "abc", CompareOptions{
		Paths:    []string{scen},
		Registry: bashRegistry(),
	})
	if err != nil || len(res.ExpectedDiff["s.md"]) != 1 {
		t.Fatalf("got (%+v, %v), want ExpectedDiff populated", res, err)
	}

	// Discover error on explicit path (e.g., unreadable directory/glob).
	badGlob := filepath.Join(dir, "[bad")
	swap(t, &osStatFn, func(string) (os.FileInfo, error) { return nil, nil })
	if _, err := runCheckoutScenarios(dir, dir, "abc", CompareOptions{
		Paths:    []string{badGlob},
		Registry: bashRegistry(),
	}); err == nil {
		t.Fatal("expected Discover error for bad glob path")
	}
	_ = fmt.Sprint()
}

func TestRenderDiffHuman(t *testing.T) {
	var buf bytes.Buffer
	RenderDiffHuman(&buf, DiffReport{
		BaselineRef: "main",
		ProposedRef: "feat",
		Verdict:     DiffVerdictSemanticRegression,
		Detail:      "check failed",
		Entries: []DiffEntry{
			{
				File:           "s.md",
				Case:           "When x",
				ACID:           "feat#ac:1",
				Verdict:        DiffVerdictSemanticRegression,
				BaselineStatus: "pass",
				ProposedStatus: "fail",
				Reason:         "unexpected status change",
			},
		},
		Summary: DiffSummary{Total: 1, SemanticRegression: 1},
	})
	out := buf.String()
	for _, want := range []string{
		"Differential Rehearse: main..feat -> FAIL_SEMANTIC_REGRESSION",
		"    check failed",
		"s.md › When x [feat#ac:1]",
		"    unexpected status change",
		"Diff Total: 1 — 0 zero_regression, 0 declared_expected_diff, 1 FAIL_SEMANTIC_REGRESSION, 0 inconclusive",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}
