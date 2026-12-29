package bots

import (
	"errors"
	"hash/maphash"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"project/internal/localfiles"
	"project/internal/models"
	"project/internal/workspace"
)

const MaxBotFileUpload = 64 << 20

type BotFileEntry struct {
	Name       string    `json:"name"`
	Path       string    `json:"path"`
	Directory  bool      `json:"directory"`
	Size       int64     `json:"size,omitempty"`
	ModifiedAt time.Time `json:"modifiedAt,omitempty"`
}

// Serialize version checks and mutations across browser uploads, workspace tools
// and WebDAV in the Controller. A bounded set of locks avoids retaining group IDs.
var fileLocks [128]sync.Mutex
var fileLockSeed = maphash.MakeSeed()

func (m FileManager) writeLock() *sync.Mutex {
	return &fileLocks[maphash.String(fileLockSeed, m.root)%uint64(len(fileLocks))]
}

type FileManager struct {
	root  string
	store workspace.Store
}

func BotFiles(bot models.Bot, scope string) (FileManager, error) {
	return botFilesAt(controlDataPath, bot, scope)
}

func botFilesAt(dataRoot string, bot models.Bot, scope string) (FileManager, error) {
	storage, err := storageForBot(bot)
	if err != nil {
		return FileManager{}, err
	}
	var name string
	switch scope {
	case "private":
		name = storage.privateWorkspace
	case "deliverables":
		name = storage.deliverables
	case "user-skills":
		name = storage.userSkills
	case "skills":
		name = storage.privateSkills
	default:
		return FileManager{}, ErrInvalid
	}
	root := filepath.Join(dataRoot, filepath.FromSlash(name))
	return FileManager{root: root, store: workspace.Store{Path: root}}, nil
}

func GroupFiles(group models.GroupChat) (FileManager, error) {
	return groupFilesAt(controlDataPath, group)
}

func groupFilesAt(dataRoot string, group models.GroupChat) (FileManager, error) {
	if !validGroupID(group.ID) {
		return FileManager{}, ErrInvalid
	}
	rel := path.Join("runtime", "users", strconv.FormatUint(group.UserID, 10), "groups", group.ID)
	root := filepath.Join(dataRoot, filepath.FromSlash(rel))
	return FileManager{root: root, store: workspace.Store{Path: root}}, nil
}

func (m FileManager) ensureRoot() error {
	if err := os.MkdirAll(m.root, 0700); err != nil {
		return err
	}
	chownBotPath(m.root)
	return nil
}

func chownBotPath(name string) {
	if os.Geteuid() != 0 {
		return
	}
	_ = os.Chown(name, botUID, botGID)
}

func (m FileManager) chownParents(name string) {
	current := path.Dir(name)
	for current != "." && current != "/" && current != "" {
		abs := filepath.Join(m.root, filepath.FromSlash(current))
		if abs == m.root {
			break
		}
		chownBotPath(abs)
		current = path.Dir(current)
	}
}

func (m FileManager) List(dir string) ([]BotFileEntry, error) {
	if err := m.ensureRoot(); err != nil {
		return nil, err
	}
	entries, err := m.store.ListDetailed(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, os.ErrNotExist
		}
		if errors.Is(err, workspace.ErrInvalid) {
			return nil, ErrInvalid
		}
		return nil, err
	}
	result := make([]BotFileEntry, 0, len(entries))
	for _, entry := range entries {
		item := BotFileEntry{Name: entry.Name, Path: entry.Name, Directory: entry.Directory, Size: entry.Size, ModifiedAt: entry.ModifiedAt}
		if dir != "" && dir != "." {
			item.Path = path.Join(dir, entry.Name)
		}
		result = append(result, item)
	}
	return result, nil
}

func (m FileManager) Open(name string) (*os.File, os.FileInfo, error) {
	if err := m.ensureRoot(); err != nil {
		return nil, nil, err
	}
	file, err := m.store.Open(name)
	if err != nil {
		if errors.Is(err, workspace.ErrInvalid) {
			return nil, nil, ErrInvalid
		}
		return nil, nil, err
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, nil, err
	}
	return file, info, nil
}

func (m FileManager) Upload(dir, relative string, source io.Reader, limit int64) (BotFileEntry, error) {
	lock := m.writeLock()
	lock.Lock()
	defer lock.Unlock()
	return m.upload(dir, relative, source, limit)
}

func (m FileManager) upload(dir, relative string, source io.Reader, limit int64) (BotFileEntry, error) {
	if err := m.ensureRoot(); err != nil {
		return BotFileEntry{}, err
	}
	dir = strings.TrimSpace(dir)
	relative = strings.TrimSpace(relative)
	if relative == "" {
		return BotFileEntry{}, ErrInvalid
	}
	if _, err := m.store.List(dir); err != nil {
		if os.IsNotExist(err) {
			return BotFileEntry{}, os.ErrNotExist
		}
		if errors.Is(err, workspace.ErrInvalid) {
			return BotFileEntry{}, ErrInvalid
		}
		return BotFileEntry{}, err
	}
	target := relative
	if dir != "" && dir != "." {
		target = dir + "/" + relative
	}
	if err := m.store.WriteReader(target, source, limit, -1); err != nil {
		if errors.Is(err, workspace.ErrInvalid) || errors.Is(err, localfiles.ErrUnsafeTarget) {
			return BotFileEntry{}, ErrInvalid
		}
		return BotFileEntry{}, err
	}
	clean := target
	abs := filepath.Join(m.root, filepath.FromSlash(clean))
	chownBotPath(abs)
	m.chownParents(clean)
	info, err := os.Stat(abs)
	if err != nil {
		return BotFileEntry{}, err
	}
	return BotFileEntry{Name: path.Base(clean), Path: clean, Size: info.Size(), ModifiedAt: info.ModTime()}, nil
}

// SaveText overwrites an existing regular file with text content.
func (m FileManager) SaveText(name, content string) (BotFileEntry, error) {
	lock := m.writeLock()
	lock.Lock()
	defer lock.Unlock()
	file, info, err := m.Open(name)
	if err != nil {
		return BotFileEntry{}, err
	}
	file.Close()
	if info.IsDir() {
		return BotFileEntry{}, ErrInvalid
	}
	dir, base := path.Split(name)
	return m.upload(strings.TrimSuffix(dir, "/"), base, strings.NewReader(content), MaxBotFileUpload)
}

func (m FileManager) Delete(name string) error {
	lock := m.writeLock()
	lock.Lock()
	defer lock.Unlock()
	return m.delete(name)
}

func (m FileManager) delete(name string) error {
	if err := m.ensureRoot(); err != nil {
		return err
	}
	if err := m.store.Remove(name); err != nil {
		if os.IsNotExist(err) {
			return os.ErrNotExist
		}
		if errors.Is(err, workspace.ErrInvalid) {
			return ErrInvalid
		}
		return err
	}
	return nil
}

func BotFileContentType(name string, file *os.File) string {
	if file != nil {
		var buf [512]byte
		n, _ := file.Read(buf[:])
		_, _ = file.Seek(0, io.SeekStart)
		if n > 0 {
			return strings.Split(http.DetectContentType(buf[:n]), ";")[0]
		}
	}
	if value := mime.TypeByExtension(path.Ext(name)); value != "" {
		return strings.Split(value, ";")[0]
	}
	return "application/octet-stream"
}
