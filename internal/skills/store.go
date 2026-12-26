package skills

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"project/internal/localfiles"
	"project/internal/workspace"
)

const MaxContent = 64 << 10

var ErrInvalid = errors.New("invalid skill name or content")
var namePattern = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$")

type Store struct{ Path string }

func (s Store) List() ([]string, error) {
	root, err := os.OpenRoot(s.Path)
	if os.IsNotExist(err) {
		return []string{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	dir, err := root.Open(".")
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	entries, err := dir.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	names := []string{}
	for _, entry := range entries {
		if !entry.IsDir() || !namePattern.MatchString(entry.Name()) {
			continue
		}
		info, err := root.Lstat(filepath.Join(entry.Name(), "SKILL.md"))
		if err == nil && info.Mode().IsRegular() {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

func (s Store) Read(name string, limit int64) (string, error) {
	return s.ReadFile(name, "", limit)
}

func (s Store) ReadFile(name, path string, limit int64) (string, error) {
	if !namePattern.MatchString(name) || limit <= 0 {
		return "", ErrInvalid
	}
	if path == "" {
		path = "SKILL.md"
	}
	files := workspace.Store{Path: s.Path}
	if path != "SKILL.md" {
		manifest, err := files.Open(name + "/SKILL.md")
		if err != nil {
			return "", ErrInvalid
		}
		manifest.Close()
	}
	file, err := files.Open(name + "/" + path)
	if errors.Is(err, workspace.ErrInvalid) {
		return "", ErrInvalid
	}
	if err != nil {
		return "", err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, min(limit, MaxContent)))
	return strings.ToValidUTF8(string(data), ""), err
}

func (s Store) Save(name, content string) error {
	return s.save(name, content, true)
}

func (s Store) Create(name, content string) error {
	return s.save(name, content, false)
}

func (s Store) save(name, content string, overwrite bool) error {
	if !namePattern.MatchString(name) || strings.TrimSpace(content) == "" || len(content) > MaxContent {
		return ErrInvalid
	}
	if err := os.MkdirAll(s.Path, 0755); err != nil {
		return err
	}
	root, err := os.OpenRoot(s.Path)
	if err != nil {
		return err
	}
	defer root.Close()
	if overwrite {
		err = root.MkdirAll(name, 0755)
	} else {
		err = root.Mkdir(name, 0755)
	}
	if !overwrite && errors.Is(err, os.ErrExist) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	info, err := root.Lstat(name)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return ErrInvalid
	}
	dir, err := root.OpenRoot(name)
	if err != nil {
		return err
	}
	defer dir.Close()
	if err := localfiles.WriteAtomic(dir, "SKILL.md", content); errors.Is(err, localfiles.ErrUnsafeTarget) {
		return ErrInvalid
	} else {
		return err
	}
}

// Move relocates a Skill into another store, replacing any same-named Skill
// there. It falls back to copying when both stores are on different filesystems.
func (s Store) Move(target Store, name string) error {
	if !namePattern.MatchString(name) {
		return ErrInvalid
	}
	source, destination := filepath.Join(s.Path, name), filepath.Join(target.Path, name)
	if _, err := os.Lstat(source); err != nil {
		return err
	}
	if err := os.MkdirAll(target.Path, 0755); err != nil {
		return err
	}
	if err := os.RemoveAll(destination); err != nil {
		return err
	}
	if err := os.Rename(source, destination); err == nil {
		return nil
	}
	if err := copyTree(source, destination); err != nil {
		return err
	}
	return os.RemoveAll(source)
}

func copyTree(source, destination string) error {
	return filepath.WalkDir(source, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		target := filepath.Join(destination, relative)
		if entry.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0644)
	})
}

func (s Store) Delete(name string) error {
	if !namePattern.MatchString(name) {
		return ErrInvalid
	}
	root, err := os.OpenRoot(s.Path)
	if err != nil {
		return err
	}
	defer root.Close()
	info, err := root.Lstat(name)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return ErrInvalid
	}
	return root.RemoveAll(name)
}
