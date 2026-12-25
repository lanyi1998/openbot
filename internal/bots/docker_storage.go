package bots

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"

	"project/internal/models"

	"github.com/google/uuid"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
)

const (
	controlDataPath         = "/app/data"
	controlSharedSkillsPath = "/app/skills/shared"
	botUID                  = 10001
	botGID                  = 10001
)

type botStorage struct {
	userDir          string
	botDir           string
	sharedWorkspace  string
	privateWorkspace string
	deliverables     string
	privateSkills    string
	privateDeps      string
}

func validGroupID(id string) bool {
	parsed, err := uuid.Parse(id)
	return err == nil && parsed.String() == id
}

func (s botStorage) groupPath(groupID string) string {
	return path.Join(s.userDir, "groups", groupID)
}

func storageForBot(bot models.Bot) (botStorage, error) {
	id, err := uuid.Parse(bot.ID)
	if err != nil || id.String() != bot.ID {
		return botStorage{}, ErrInvalid
	}
	userDir := path.Join("runtime", "users", owner(bot))
	botDir := path.Join(userDir, "bots", bot.ID)
	return botStorage{
		userDir: userDir, botDir: botDir,
		sharedWorkspace:  path.Join(userDir, "workspace"),
		privateWorkspace: path.Join(botDir, "workspace"),
		deliverables:     path.Join(botDir, "deliverables"),
		privateSkills:    path.Join(botDir, "skills"),
		privateDeps:      path.Join(botDir, "deps"),
	}, nil
}

// Docker interprets bind sources on the host, so use the source of the
// control container's existing mounts instead of its internal paths.
func bindSource(mounts []container.MountPoint, target string, writable bool) (string, error) {
	for _, item := range mounts {
		if item.Destination == target && item.Type == mount.TypeBind && path.IsAbs(item.Source) && (!writable || item.RW) {
			return path.Clean(item.Source), nil
		}
	}
	access := ""
	if writable {
		access = "writable "
	}
	return "", stageError("Docker bind mount", fmt.Sprintf("Control container requires a %shost directory bind mount at %s", access, target), nil)
}

func controlStorageSources(mounts []container.MountPoint) (string, string, error) {
	data, err := bindSource(mounts, controlDataPath, true)
	if err != nil {
		return "", "", err
	}
	sharedSkills, err := bindSource(mounts, controlSharedSkillsPath, false)
	return data, sharedSkills, err
}

func (s botStorage) mounts(dataSource, sharedSkillsSource string, groups ...string) []mount.Mount {
	mounts := []mount.Mount{
		{Type: mount.TypeBind, Source: sharedSkillsSource, Target: "/skills/shared", ReadOnly: true},
		{Type: mount.TypeBind, Source: path.Join(dataSource, s.privateSkills), Target: "/skills/private"},
		{Type: mount.TypeBind, Source: path.Join(dataSource, s.sharedWorkspace), Target: "/workspace/shared"},
		{Type: mount.TypeBind, Source: path.Join(dataSource, s.privateWorkspace), Target: "/workspace/private"},
		{Type: mount.TypeBind, Source: path.Join(dataSource, s.deliverables), Target: "/workspace/deliverables"},
		{Type: mount.TypeBind, Source: path.Join(dataSource, s.privateDeps), Target: "/opt/openbot/deps"},
	}
	for _, groupID := range groups {
		if !validGroupID(groupID) {
			continue
		}
		mounts = append(mounts, mount.Mount{Type: mount.TypeBind, Source: path.Join(dataSource, s.groupPath(groupID)), Target: "/workspace/groups/" + groupID})
	}
	return mounts
}

func sameMounts(actual []container.MountPoint, expected []mount.Mount) bool {
	if len(actual) != len(expected) {
		return false
	}
	for _, want := range expected {
		if !slices.ContainsFunc(actual, func(item container.MountPoint) bool {
			return item.Type == want.Type && item.Source == want.Source && item.Destination == want.Target && item.RW == !want.ReadOnly
		}) {
			return false
		}
	}
	return true
}

func (s botStorage) parents() []string {
	return []string{"runtime", "runtime/users", s.userDir, path.Dir(s.botDir), s.botDir}
}

func (d *DockerRuntime) DeleteUserStorage(user uint64) error {
	dataRoot := controlDataPath
	if d.HostMode {
		abs, err := filepath.Abs("data")
		if err != nil {
			return operationError("Docker bind mount", "Resolve local data directory", err)
		}
		dataRoot = abs
	}
	root, err := os.OpenRoot(dataRoot)
	if err != nil {
		return operationError("Docker bind mount", "Open control data directory", err)
	}
	defer root.Close()
	name := path.Join("runtime", "users", strconv.FormatUint(user, 10))
	if err := root.RemoveAll(name); err != nil {
		return operationError("Docker bind mount", "Remove user storage", err)
	}
	return nil
}

func storageDirectory(root *os.Root, name string) error {
	info, err := root.Lstat(name)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return stageError("Docker bind mount", fmt.Sprintf("Storage path %s is not a directory", name), ErrInvalid)
	}
	return nil
}

func ensureStorageDirectory(root *os.Root, name string) error {
	if err := root.Mkdir(name, 0700); err != nil && !os.IsExist(err) {
		return err
	}
	return storageDirectory(root, name)
}

func (s botStorage) prepare(root *os.Root, uid, gid int, groups ...string) error {
	return s.prepareWithOwner(root, &uid, &gid, groups...)
}

func (s botStorage) prepareHost(root *os.Root, groups ...string) error {
	return s.prepareWithOwner(root, nil, nil, groups...)
}

func (s botStorage) prepareWithOwner(root *os.Root, uid, gid *int, groups ...string) error {
	for _, name := range s.parents() {
		if err := ensureStorageDirectory(root, name); err != nil {
			return err
		}
	}
	writable := []string{s.sharedWorkspace, s.privateWorkspace, s.deliverables, s.privateSkills, s.privateDeps}
	if len(groups) > 0 {
		groupsRoot := path.Join(s.userDir, "groups")
		if err := ensureStorageDirectory(root, groupsRoot); err != nil {
			return err
		}
		for _, groupID := range groups {
			if validGroupID(groupID) {
				writable = append(writable, s.groupPath(groupID))
			}
		}
	}
	// The Bot image runs as a non-root user. Set ownership on the writable
	// mount directories while keeping their parent directories private.
	for _, name := range writable {
		if err := ensureStorageDirectory(root, name); err != nil {
			return err
		}
		dir, err := root.Open(name)
		if err != nil {
			return err
		}
		if uid != nil && gid != nil {
			err = dir.Chown(*uid, *gid)
			if err == nil {
				err = dir.Chmod(0700)
			}
		} else {
			err = dir.Chmod(0777)
		}
		if err := errors.Join(err, dir.Close()); err != nil {
			return err
		}
	}
	return nil
}

func (s botStorage) remove(root *os.Root) error {
	for _, name := range s.parents() {
		if err := storageDirectory(root, name); os.IsNotExist(err) {
			return nil
		} else if err != nil {
			return err
		}
	}
	return root.RemoveAll(s.botDir)
}
