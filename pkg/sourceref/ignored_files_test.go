package sourceref

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// writeTree writes rel→content files below root, creating parent directories.
func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func runGitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func chdirT(t *testing.T, dir string) {
	t.Helper()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
}

// The Lean wallet shape: a nested project whose own .gitignore anchors
// /.lake/, with Lean's compiled binary under .lake/build/bin. The scan must
// see tracked and untracked-but-not-ignored files, and never an ignored one,
// whether it runs from the repository root or from the nested directory.
// specscore:verifies https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/code/deps#ac:ignored-build-output-not-scanned
func TestExpandGlobPattern_RespectsGitignore(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		".gitignore":                          "node_modules/\n",
		"tracked.go":                          "package x\n",
		"deleted.go":                          "package x\n",
		"node_modules/dep/index.js":           "x\n",
		"proj/.gitignore":                     "/.lake/\n",
		"proj/src/a.go":                       "package a\n",
		"proj/.lake/build/bin/formal-audit":   strings.Repeat("x", 70*1024) + "\n",
		"proj/.lake/build/lib/Wallet.olean":   "binary\n",
		"proj/nested/.lake/kept-not-anchored": "kept\n",
	})
	runGitIn(t, root, "init", "-b", "main")
	runGitIn(t, root, "config", "user.email", "scan@example.test")
	runGitIn(t, root, "config", "user.name", "scan test")
	runGitIn(t, root, "add", ".gitignore", "tracked.go", "deleted.go", "proj/.gitignore", "proj/src/a.go")
	runGitIn(t, root, "commit", "-m", "fixture")
	// Deleted from the working tree but still in the index: never listed.
	if err := os.Remove(filepath.Join(root, "deleted.go")); err != nil {
		t.Fatal(err)
	}
	// Untracked and not ignored: listed.
	writeTree(t, root, map[string]string{"proj/new.go": "package a\n"})

	chdirT(t, root)
	got, err := ExpandGlobPattern("**/*")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{".gitignore", "proj/.gitignore", "proj/nested/.lake/kept-not-anchored", "proj/new.go", "proj/src/a.go", "tracked.go"}
	if !slices.Equal(got, want) {
		t.Fatalf("from repository root:\n got %q\nwant %q", got, want)
	}

	chdirT(t, filepath.Join(root, "proj"))
	got, err = ExpandGlobPattern("**/*")
	if err != nil {
		t.Fatal(err)
	}
	want = []string{".gitignore", "nested/.lake/kept-not-anchored", "new.go", "src/a.go"}
	if !slices.Equal(got, want) {
		t.Fatalf("from nested project:\n got %q\nwant %q", got, want)
	}
	if got, _ := ExpandGlobPattern("src/*.go"); !slices.Equal(got, []string{"src/a.go"}) {
		t.Fatalf("glob still filters the git file set: %q", got)
	}
}

// Outside a git work tree there is no ignore file set to consult, so the
// historical walk of every file stays in force.
func TestExpandGlobPattern_WalksOutsideGit(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{".gitignore": "/.lake/\n", ".lake/out": "x\n", "a.go": "package a\n"})
	chdirT(t, root)
	got, err := ExpandGlobPattern("**/*")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{".gitignore", ".lake/out", "a.go"}; !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// specscore:verifies https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/code/deps#ac:oversized-file-skipped-with-warning
func TestScanFiles_SkipsFileWithOverlongLine(t *testing.T) {
	dir := t.TempDir()
	long := filepath.Join(dir, "long.bin")
	body := "// " + "specscore:feature/before\n" + strings.Repeat("x", 70*1024) + "\n// " + "specscore:feature/after\n"
	if err := os.WriteFile(long, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	ok := filepath.Join(dir, "ok.go")
	if err := os.WriteFile(ok, []byte("// "+"specscore:feature/kept\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	result, err := ScanFiles([]string{long, ok})
	if err != nil {
		t.Fatalf("an over-long line must not abort the scan: %v", err)
	}
	if _, found := result.FileRefs[long]; found {
		t.Fatalf("a skipped file contributes no references: %v", result.FileRefs[long])
	}
	if reason := result.Skipped[long]; !strings.Contains(reason, "64 KiB") {
		t.Fatalf("skip reason must name the limit, got %q", reason)
	}
	if len(result.FileRefs[ok]) != 1 {
		t.Fatalf("other files are still scanned: %v", result.FileRefs)
	}
}

// Only regular files are scanned. A symlink to a directory, a dangling
// symlink, and a FIFO cannot be read as a file, so they are dropped instead
// of aborting the scan; a symlink to a regular file is read, as before. Git
// lists symlinks like files, so the rule holds inside git and outside it.
// specscore:verifies https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/code/deps#ac:ignored-build-output-not-scanned
func TestExpandGlobPattern_OnlyRegularFiles(t *testing.T) {
	for _, inGit := range []bool{true, false} {
		root := t.TempDir()
		writeTree(t, root, map[string]string{"a.go": "package a\n", "sub/b.go": "package b\n"})
		for link, target := range map[string]string{"dirlink": "sub", "broken": "missing", "filelink.go": "a.go"} {
			if err := os.Symlink(target, filepath.Join(root, link)); err != nil {
				t.Fatal(err)
			}
		}
		if err := exec.Command("mkfifo", filepath.Join(root, "fifo")).Run(); err != nil {
			t.Fatal(err)
		}
		if inGit {
			runGitIn(t, root, "init", "-q")
			runGitIn(t, root, "add", "a.go", "sub", "dirlink", "broken", "filelink.go")
		}
		chdirT(t, root)
		got, err := ExpandGlobPattern("")
		if err != nil {
			t.Fatal(err)
		}
		if want := []string{"a.go", "filelink.go", "sub/b.go"}; !slices.Equal(got, want) {
			// Never pass the FIFO on: opening it for reading blocks.
			t.Errorf("inGit=%v: ExpandGlobPattern = %v, want %v", inGit, got, want)
			continue
		}
		if _, err := ScanFiles(got); err != nil {
			t.Errorf("inGit=%v: ScanFiles: %v", inGit, err)
		}
	}
}

// SourceFiles lists a directory's files as code deps sees them: inside a git
// work tree without the ignored ones, outside it every regular file; always
// joined to the directory and sorted, whatever the working directory.
// specscore:verifies https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/code/deps#ac:ignored-build-output-not-scanned
func TestSourceFiles(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"outside.lean":            "x\n",
		"models/.gitignore":       ".scratch/\n",
		"models/B.lean":           "x\n",
		"models/A/A.lean":         "x\n",
		"models/.scratch/S.lean":  "x\n",
		"models/.scratch/s.yaml":  "x\n",
		"models/A/untracked.lean": "x\n",
	})
	runGitIn(t, root, "init", "-q")
	runGitIn(t, root, "add", "models/B.lean", "models/A/A.lean")
	chdirT(t, t.TempDir())
	models := filepath.Join(root, "models")
	want := []string{filepath.Join(models, ".gitignore"), filepath.Join(models, "A", "A.lean"),
		filepath.Join(models, "A", "untracked.lean"), filepath.Join(models, "B.lean")}
	if got := SourceFiles(models); !slices.Equal(got, want) {
		t.Fatalf("in git: %v, want %v", got, want)
	}

	plain := t.TempDir()
	writeTree(t, plain, map[string]string{"b/x.lean": "x\n", "a.lean": "x\n", ".gitignore": "b/\n"})
	want = []string{filepath.Join(plain, ".gitignore"), filepath.Join(plain, "a.lean"), filepath.Join(plain, "b", "x.lean")}
	if got := SourceFiles(plain); !slices.Equal(got, want) {
		t.Fatalf("outside git: %v, want %v", got, want)
	}
}
