package skills

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestInstallHimalaya(t *testing.T) {
	for _, state := range []string{"new", "custom", "disabled", "deleted"} {
		t.Run(state, func(t *testing.T) {
			t.Setenv("OPENBOT_SKILLS_DIR", t.TempDir())
			t.Setenv("OPENBOT_SKILLS_DISABLED_DIR", t.TempDir())
			shared := Store{Path: SharedDir()}
			disabled := Store{Path: DisabledDir()}
			switch state {
			case "custom":
				if err := shared.Create("himalaya", "custom"); err != nil {
					t.Fatal(err)
				}
			case "disabled":
				if err := disabled.Create("himalaya", "disabled"); err != nil {
					t.Fatal(err)
				}
			case "deleted":
				if err := InstallHimalaya(); err != nil {
					t.Fatal(err)
				}
				if err := shared.Delete("himalaya"); err != nil {
					t.Fatal(err)
				}
			}
			if err := InstallHimalaya(); err != nil {
				t.Fatal(err)
			}
			content, err := shared.Read("himalaya", 2400)
			switch state {
			case "new":
				if err != nil || content == "" || content != himalayaSkill {
					t.Fatalf("incomplete runtime Skill: %d bytes, %v", len(content), err)
				}
			case "custom":
				if err != nil || content != "custom" {
					t.Fatalf("custom Skill changed: %v", err)
				}
			default:
				if names, err := shared.List(); err != nil || len(names) != 0 {
					t.Fatalf("unexpected shared Skills: %v, %v", names, err)
				}
			}
		})
	}
}

func TestSkillStoreConfinesManifestOperations(t *testing.T) {
	root := t.TempDir()
	store := Store{Path: filepath.Join(root, "skills")}
	if err := store.Save("daily-report", "# Daily report"); err != nil {
		t.Fatal(err)
	}
	content, err := store.Read("daily-report", MaxContent)
	if err != nil || content != "# Daily report" {
		t.Fatalf("read: %q %v", content, err)
	}
	names, err := store.List()
	if err != nil || len(names) != 1 || names[0] != "daily-report" {
		t.Fatalf("list: %v %v", names, err)
	}
	if err := store.Save("../outside", "bad"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("path traversal: %v", err)
	}
	outside := filepath.Join(root, "outside")
	if err := os.WriteFile(outside, []byte("private test data"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(store.Path, "link"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(store.Path, "link", "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Read("link", MaxContent); !errors.Is(err, ErrInvalid) {
		t.Fatalf("symlink read: %v", err)
	}
	if err := store.Save("link", "changed"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("symlink save: %v", err)
	}
}

func TestSkillStoreReadsCompanionFiles(t *testing.T) {
	store := Store{Path: t.TempDir()}
	dir := filepath.Join(store.Path, "daily-report")
	if err := os.MkdirAll(filepath.Join(dir, "references"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("# Daily report"), 0644); err != nil {
		t.Fatal(err)
	}
	companion := filepath.Join(dir, "references", "template.md")
	if err := os.WriteFile(companion, []byte("Report template"), 0644); err != nil {
		t.Fatal(err)
	}
	names, err := store.List()
	if err != nil || len(names) != 1 || names[0] != "daily-report" {
		t.Fatalf("list: %v %v", names, err)
	}
	for _, tc := range []struct {
		path string
		want string
	}{
		{"", "# Daily report"},
		{"references/template.md", "Report template"},
	} {
		content, err := store.ReadFile("daily-report", tc.path, MaxContent)
		if err != nil || content != tc.want {
			t.Fatalf("read %q: %q %v", tc.path, content, err)
		}
	}
	if err := os.Symlink(companion, filepath.Join(dir, "linked.md")); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"../other/SKILL.md", "/SKILL.md", "references/../SKILL.md", "linked.md", ".hidden"} {
		if _, err := store.ReadFile("daily-report", path, MaxContent); !errors.Is(err, ErrInvalid) {
			t.Errorf("invalid path %q: %v", path, err)
		}
	}
	if err := os.Mkdir(filepath.Join(store.Path, "other"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(store.Path, "other", "notes.md"), []byte("not an installed Skill"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ReadFile("other", "notes.md", MaxContent); !errors.Is(err, ErrInvalid) {
		t.Errorf("directory without a Skill manifest: %v", err)
	}
}
