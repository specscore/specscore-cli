package sourceref

import (
	"os"
	"path/filepath"
	"testing"
)

func TestScanMarkdownLines(t *testing.T) {
	content := "# a\r\n```go\n# in fence\n    ```\n```\n```x``` span\n    ~~~\n<!-- c --> # b\n<!--\n# in comment\n-->\n# c\n# d\n"
	var live []string
	ScanMarkdownLines(content, func(line string, isLive bool) bool {
		if isLive {
			live = append(live, line)
		}
		return line != "# c"
	})
	want := []string{"# a", "```x``` span", "    ~~~", "# c"}
	if len(live) != len(want) {
		t.Fatalf("live lines %q, want %q", live, want)
	}
	for i := range want {
		if live[i] != want[i] {
			t.Fatalf("live lines %q, want %q", live, want)
		}
	}
}

func TestProjectResolvers(t *testing.T) {
	base := t.TempDir()
	if err := os.MkdirAll(filepath.Join(base, "nested", "deep"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "nested", "specscore.yaml"), []byte("project:\n  title: n\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	resolverFor := ProjectResolvers(base, base)
	nested := resolverFor(filepath.Join("nested", "deep", "a.md"))
	if nested.specRoot != filepath.Join(base, "nested", "spec") {
		t.Fatalf("nested project: %s", nested.specRoot)
	}
	if resolverFor(filepath.Join("nested", "deep", "b.md")) != nested || resolverFor(filepath.Join("nested", "c.md")) != nested {
		t.Fatal("one resolver per project root")
	}
	if top := resolverFor("a.md"); top.specRoot != filepath.Join(base, "spec") {
		t.Fatalf("fallback project: %s", top.specRoot)
	}
}
