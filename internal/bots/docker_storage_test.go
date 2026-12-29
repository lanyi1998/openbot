package bots

import (
	"errors"
	"os"
	"path"
	"testing"

	"project/internal/models"

	"github.com/google/uuid"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
)

func TestBotStorageBindMounts(t *testing.T) {
	bot := models.Bot{UserID: 42, ID: uuid.NewString()}
	storage, err := storageForBot(bot)
	if err != nil {
		t.Fatal(err)
	}
	const data = "/var/app/openbot/data"
	const skills = "/var/app/openbot/skills/shared"
	controlMounts := []container.MountPoint{
		{Type: mount.TypeBind, Source: data, Destination: controlDataPath, RW: true},
		{Type: mount.TypeBind, Source: skills, Destination: controlSharedSkillsPath},
	}
	dataSource, err := bindSource(controlMounts, controlDataPath, true)
	if err != nil || dataSource != data {
		t.Fatalf("unexpected bind source: %q %v", dataSource, err)
	}
	skillsSource, err := bindSource(controlMounts, controlSharedSkillsPath, false)
	if err != nil || skillsSource != skills {
		t.Fatalf("unexpected shared skills source: %q %v", skillsSource, err)
	}
	mounts := storage.mounts(dataSource, skillsSource)
	expected := map[string]string{
		"/skills/user":            path.Join(data, "runtime/users/42/skills"),
		"/skills/shared":          skills,
		"/workspace/shared":       path.Join(data, "runtime/users/42/workspace"),
		"/workspace/private":      path.Join(data, "runtime/users/42/bots", bot.ID, "workspace"),
		"/workspace/deliverables": path.Join(data, "runtime/users/42/bots", bot.ID, "deliverables"),
		"/skills/private":         path.Join(data, "runtime/users/42/bots", bot.ID, "skills"),
	}
	var actual []container.MountPoint
	for _, item := range mounts {
		if item.Type != mount.TypeBind || item.Source != expected[item.Target] || item.ReadOnly != (item.Target == "/skills/shared") {
			t.Fatalf("unexpected mount: %+v", item)
		}
		actual = append(actual, container.MountPoint{Type: item.Type, Source: item.Source, Destination: item.Target, RW: !item.ReadOnly})
		delete(expected, item.Target)
	}
	if len(expected) != 0 || !sameMounts(actual, mounts) {
		t.Fatalf("missing mounts: %v", expected)
	}
	actual[0].Type = mount.TypeVolume
	if sameMounts(actual, mounts) {
		t.Fatal("a previously created volume mount must trigger container replacement")
	}
	controlMounts[0].Type = mount.TypeVolume
	if _, err := bindSource(controlMounts, controlDataPath, true); err == nil {
		t.Fatal("a Docker volume must not be used as a host bind source")
	}
	controlMounts[0].Type, controlMounts[0].RW = mount.TypeBind, false
	if _, err := bindSource(controlMounts, controlDataPath, true); err == nil {
		t.Fatal("control data must be writable")
	}
}

func TestBotStorageDirectoryLifecycle(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	newStorage := func(user uint64) botStorage {
		t.Helper()
		storage, err := storageForBot(models.Bot{UserID: user, ID: uuid.NewString()})
		if err != nil {
			t.Fatal(err)
		}
		if err := storage.prepare(root, os.Getuid(), os.Getgid()); err != nil {
			t.Fatal(err)
		}
		return storage
	}
	first := newStorage(42)
	second := newStorage(42)
	other := newStorage(43)
	if first.sharedWorkspace != second.sharedWorkspace || first.sharedWorkspace == other.sharedWorkspace || first.botDir == second.botDir {
		t.Fatal("unexpected Bot or user directory isolation")
	}
	if first.userSkills != second.userSkills || first.userSkills == other.userSkills {
		t.Fatal("unexpected user Skill directory isolation")
	}
	keep := []string{path.Join(first.userSkills, "user.txt"), path.Join(first.sharedWorkspace, "shared.txt"), path.Join(second.privateWorkspace, "other-bot.txt"), path.Join(other.privateSkills, "other-user.txt")}
	private := path.Join(first.privateWorkspace, "private.txt")
	for _, name := range append(keep, private) {
		if err := root.WriteFile(name, []byte("data"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := first.prepare(root, os.Getuid(), os.Getgid()); err != nil {
		t.Fatal(err)
	}
	if data, err := root.ReadFile(private); err != nil || string(data) != "data" {
		t.Fatalf("recreation lost private data: %q %v", data, err)
	}
	for range 2 {
		if err := first.remove(root); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := root.Stat(first.botDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("private directories remain after deletion: %v", err)
	}
	for _, name := range keep {
		if data, err := root.ReadFile(name); err != nil || string(data) != "data" {
			t.Fatalf("deletion affected %s: %q %v", name, data, err)
		}
	}
}

func TestBotStorageRejectsUnsafeDirectory(t *testing.T) {
	if _, err := storageForBot(models.Bot{UserID: 1, ID: "../../other"}); err == nil {
		t.Fatal("invalid Bot ID accepted")
	}
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	storage, err := storageForBot(models.Bot{UserID: 1, ID: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	if err := root.MkdirAll("runtime/users", 0700); err != nil {
		t.Fatal(err)
	}
	if err := root.Symlink("..", storage.userDir); err != nil {
		t.Fatal(err)
	}
	if err := storage.prepare(root, os.Getuid(), os.Getgid()); err == nil {
		t.Fatal("a symlink in a storage parent was accepted")
	}
	if err := storage.remove(root); err == nil {
		t.Fatal("deletion through a symlink was accepted")
	}
}
