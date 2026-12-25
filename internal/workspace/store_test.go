package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestWorkspaceTextFilesAndBoundary(t *testing.T) {
	root := t.TempDir()
	store := Store{Path: root}
	if err := store.Write("reports/daily.md", "Report"); err != nil {
		t.Fatal(err)
	}
	content, err := store.Read("reports/daily.md")
	if err != nil || content != "Report" {
		t.Fatalf("read %q %v", content, err)
	}
	entries, err := store.List("reports")
	if err != nil || len(entries) != 1 || entries[0].Name != "daily.md" {
		t.Fatalf("entries: %v %v", entries, err)
	}
	for _, name := range []string{"../outside", "/absolute", "reports/../x", ".env", "sub/.env.local"} {
		if err := store.Write(name, "blocked"); !errors.Is(err, ErrInvalid) {
			t.Fatalf("path accepted: %s %v", name, err)
		}
	}
	target := t.TempDir()
	if err := os.Symlink(target, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	if err := store.Write("link/new.md", "blocked"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("symlink accepted: %v", err)
	}
	entriesOutside, err := os.ReadDir(target)
	if err != nil || len(entriesOutside) != 0 {
		t.Fatal("outside modified")
	}
}
