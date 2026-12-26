package workspace

import (
	"errors"
	"io"
	"os"
	"path"
	"project/internal/localfiles"
	"sort"
	"strings"
	"time"
	"unicode"
)

const MaxFileSize = 1 << 20
const MaxReadSize = 64 << 10
const MaxAttachmentSize = 25 << 20

var ErrInvalid = errors.New("invalid workspace path or content")

type Store struct{ Path string }
type Entry struct {
	Name       string    `json:"name"`
	Directory  bool      `json:"directory"`
	Size       int64     `json:"size,omitempty"`
	ModifiedAt time.Time `json:"modifiedAt,omitempty"`
}
type Request struct {
	Action  string `json:"action"`
	Scope   string `json:"scope"`
	Path    string `json:"path"`
	Content string `json:"content,omitempty"`
}

func relative(name string, allowRoot bool) (string, error) {
	if name == "" || name == "." {
		if allowRoot {
			return ".", nil
		}
		return "", ErrInvalid
	}
	if len(name) > 1024 || strings.HasPrefix(name, "/") || strings.Contains(name, "\\") {
		return "", ErrInvalid
	}
	for _, part := range strings.Split(name, "/") {
		if part == "" || strings.HasPrefix(part, ".") || len(part) > 240 {
			return "", ErrInvalid
		}
		for _, r := range part {
			if unicode.IsControl(r) {
				return "", ErrInvalid
			}
		}
	}
	return name, nil
}

func regularPath(root *os.Root, name string) error {
	current := ""
	for _, part := range strings.Split(name, "/") {
		current = path.Join(current, part)
		info, err := root.Lstat(current)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return ErrInvalid
		}
	}
	return nil
}

func (s Store) List(name string) ([]Entry, error) {
	return s.list(name, 200)
}

// ListDetailed returns all visible entries with size and modification time.
func (s Store) ListDetailed(name string) ([]Entry, error) {
	return s.list(name, -1)
}

func (s Store) list(name string, limit int) ([]Entry, error) {
	name, err := relative(name, true)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(s.Path)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if err := regularPath(root, name); err != nil {
		return nil, err
	}
	dir, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	entries, err := dir.ReadDir(limit)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	result := []Entry{}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".") || entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return nil, err
		}
		item := Entry{Name: entry.Name(), Directory: entry.IsDir(), ModifiedAt: info.ModTime()}
		if !item.Directory {
			item.Size = info.Size()
		}
		result = append(result, item)
	}
	sort.SliceStable(result, func(i, j int) bool {
		if result[i].Directory != result[j].Directory {
			return result[i].Directory
		}
		return strings.ToLower(result[i].Name) < strings.ToLower(result[j].Name)
	})
	return result, nil
}

func (s Store) Open(name string) (*os.File, error) {
	return s.OpenEntry(name, false)
}

// OpenEntry applies the workspace's path and symlink checks to WebDAV directories too.
func (s Store) OpenEntry(name string, allowDir bool) (*os.File, error) {
	name, err := relative(name, allowDir)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(s.Path)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if err := regularPath(root, name); err != nil {
		return nil, err
	}
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() && !(allowDir && info.IsDir()) {
		return nil, ErrInvalid
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	actual, err := file.Stat()
	if err != nil || !os.SameFile(info, actual) {
		file.Close()
		return nil, ErrInvalid
	}
	return file, nil
}

func (s Store) Read(name string) (string, error) {
	file, err := s.Open(name)
	if err != nil {
		return "", err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, MaxReadSize))
	return strings.ToValidUTF8(string(data), ""), err
}

func (s Store) Remove(name string) error {
	name, err := relative(name, false)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(s.Path)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := regularPath(root, name); err != nil {
		return err
	}
	return root.RemoveAll(name)
}

func (s Store) Write(name, content string) error {
	if len(content) > MaxFileSize {
		return ErrInvalid
	}
	return s.WriteReader(name, strings.NewReader(content), MaxFileSize, int64(len(content)))
}

func (s Store) WriteReader(name string, source io.Reader, limit, expected int64) error {
	name, err := relative(name, false)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(s.Path)
	if err != nil {
		return err
	}
	defer root.Close()
	dirName := path.Dir(name)
	if err := ensureDirectories(root, dirName); err != nil {
		return err
	}
	dir, err := root.OpenRoot(dirName)
	if err != nil {
		return err
	}
	defer dir.Close()
	_, err = localfiles.WriteAtomicReader(dir, path.Base(name), source, 0644, limit, expected)
	if errors.Is(err, localfiles.ErrUnsafeTarget) {
		return ErrInvalid
	}
	return err
}

func ensureDirectories(root *os.Root, name string) error {
	if name == "." {
		return nil
	}
	current := ""
	for _, part := range strings.Split(name, "/") {
		current = path.Join(current, part)
		info, err := root.Lstat(current)
		if os.IsNotExist(err) {
			if err := root.Mkdir(current, 0755); err != nil && !os.IsExist(err) {
				return err
			}
			info, err = root.Lstat(current)
		}
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return ErrInvalid
		}
	}
	return nil
}
