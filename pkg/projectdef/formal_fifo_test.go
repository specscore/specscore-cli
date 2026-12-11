//go:build unix

package projectdef

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestFormalToolchainFifoIsRejected(t *testing.T) {
	root := formalRoot(t, lean4Block("specs/credits/other"))
	dir := filepath.Join(root, "specs", "credits", "other")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir, "lean-toolchain"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadSpecConfig(root); err == nil || !strings.Contains(err.Error(), "has no lean-toolchain file") {
		t.Fatalf("a FIFO is not a pinned toolchain file: %v", err)
	}
}
