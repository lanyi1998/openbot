package skills

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const (
	MaxArchiveSize   = 32 << 20
	MaxExtractedSize = 64 << 20
	MaxArchiveFiles  = 500
	MaxArchiveDepth  = 6
	MaxSkillFileSize = 16 << 20
)

var ErrArchive = errors.New("invalid skill archive")
var ErrConflict = errors.New("skill already exists")

func ValidName(name string) bool { return namePattern.MatchString(name) }

func SanitizeName(value string) string {
	value = strings.TrimSuffix(strings.TrimSpace(value), ".zip")
	var b strings.Builder
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	name := strings.Trim(b.String(), "-")
	for len(name) > 64 {
		name = name[:64]
	}
	return name
}

// ImportZip validates and extracts a skill archive into the store.
// Each skill is a directory containing SKILL.md; a root-level SKILL.md uses defaultName.
func (s Store) ImportZip(data []byte, defaultName string, overwrite bool) ([]string, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("%w: 压缩包为空", ErrArchive)
	}
	if len(data) > MaxArchiveSize {
		return nil, fmt.Errorf("%w: 压缩包不能超过 32MB", ErrArchive)
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("%w: 无法解析 ZIP 压缩包", ErrArchive)
	}
	if len(archive.File) == 0 {
		return nil, fmt.Errorf("%w: 压缩包为空", ErrArchive)
	}
	if len(archive.File) > MaxArchiveFiles {
		return nil, fmt.Errorf("%w: 压缩包内文件数量不能超过 %d 个", ErrArchive, MaxArchiveFiles)
	}
	if err := os.MkdirAll(s.Path, 0755); err != nil {
		return nil, err
	}
	staging, err := os.MkdirTemp(s.Path, ".upload-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(staging)
	extractDir := filepath.Join(staging, "extract")
	if err := os.MkdirAll(extractDir, 0755); err != nil {
		return nil, err
	}
	extractRoot, err := os.OpenRoot(extractDir)
	if err != nil {
		return nil, err
	}
	defer extractRoot.Close()

	var total int64
	for _, entry := range archive.File {
		if err := extractZipEntry(extractRoot, entry, &total); err != nil {
			return nil, err
		}
	}

	type candidate struct {
		name   string
		source string
	}
	var candidates []candidate
	if info, err := os.Stat(filepath.Join(extractDir, "SKILL.md")); err == nil && info.Mode().IsRegular() {
		name := SanitizeName(defaultName)
		if !ValidName(name) {
			return nil, fmt.Errorf("%w: 压缩包根目录包含 SKILL.md，请填写合法的 Skill 名称", ErrArchive)
		}
		candidates = append(candidates, candidate{name: name, source: extractDir})
	} else {
		entries, err := os.ReadDir(extractDir)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			name := entry.Name()
			if name == "__MACOSX" || strings.HasPrefix(name, ".") {
				continue
			}
			if info, err := os.Stat(filepath.Join(extractDir, name, "SKILL.md")); err == nil && info.Mode().IsRegular() {
				if !ValidName(name) {
					return nil, fmt.Errorf("%w: Skill 目录名不合法：%s（仅支持字母、数字、_、-）", ErrArchive, name)
				}
				candidates = append(candidates, candidate{name: name, source: filepath.Join(extractDir, name)})
			}
		}
	}
	if len(candidates) == 0 {
		return nil, fmt.Errorf("%w: 未找到包含 SKILL.md 的 Skill 目录", ErrArchive)
	}

	names := make([]string, 0, len(candidates))
	seen := map[string]struct{}{}
	for _, item := range candidates {
		if _, ok := seen[item.name]; ok {
			return nil, fmt.Errorf("%w: Skill 名称重复：%s", ErrArchive, item.name)
		}
		seen[item.name] = struct{}{}
		manifestPath := filepath.Join(item.source, "SKILL.md")
		info, err := os.Stat(manifestPath)
		if err != nil || !info.Mode().IsRegular() || info.Size() > MaxContent {
			return nil, fmt.Errorf("%w: %s 的 SKILL.md 缺失或超过 64KB", ErrArchive, item.name)
		}
		content, err := os.ReadFile(manifestPath)
		if err != nil || strings.TrimSpace(string(content)) == "" {
			return nil, fmt.Errorf("%w: %s 的 SKILL.md 为空", ErrArchive, item.name)
		}
		if !overwrite {
			if _, err := os.Lstat(filepath.Join(s.Path, item.name)); err == nil {
				return nil, fmt.Errorf("%w：%s", ErrConflict, item.name)
			}
		}
		names = append(names, item.name)
	}

	storeRoot, err := os.OpenRoot(s.Path)
	if err != nil {
		return nil, err
	}
	defer storeRoot.Close()
	for _, item := range candidates {
		if err := storeRoot.RemoveAll(item.name); err != nil {
			return nil, err
		}
		if err := os.Rename(item.source, filepath.Join(s.Path, item.name)); err != nil {
			return nil, err
		}
	}
	return names, nil
}

func extractZipEntry(root *os.Root, entry *zip.File, total *int64) error {
	raw := entry.Name
	if raw == "" || strings.ContainsAny(raw, "\\\x00") || strings.HasPrefix(raw, "/") || strings.Contains(raw, ":") {
		return fmt.Errorf("%w: 压缩包包含不安全的路径", ErrArchive)
	}
	cleaned := path.Clean(raw)
	if cleaned == "." {
		return nil
	}
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return fmt.Errorf("%w: 压缩包包含路径穿越条目", ErrArchive)
	}
	parts := strings.Split(cleaned, "/")
	if len(parts) > MaxArchiveDepth {
		return fmt.Errorf("%w: 压缩包目录层级过深", ErrArchive)
	}
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || strings.HasPrefix(part, ".") || len(part) > 255 {
			return fmt.Errorf("%w: 压缩包包含非法文件名", ErrArchive)
		}
	}
	if parts[0] == "__MACOSX" {
		return nil
	}
	mode := entry.Mode()
	if mode&fs.ModeSymlink != 0 || (!mode.IsRegular() && !mode.IsDir() && mode.Type() != 0) {
		return fmt.Errorf("%w: 压缩包不能包含符号链接或特殊文件", ErrArchive)
	}
	target := filepath.FromSlash(cleaned)
	if entry.FileInfo().IsDir() || strings.HasSuffix(raw, "/") {
		return root.MkdirAll(target, 0755)
	}
	if entry.UncompressedSize64 > MaxSkillFileSize {
		return fmt.Errorf("%w: 单个文件不能超过 16MB", ErrArchive)
	}
	remaining := int64(MaxExtractedSize) - *total
	if remaining <= 0 {
		return fmt.Errorf("%w: 解压后总大小超过 64MB", ErrArchive)
	}
	if err := root.MkdirAll(filepath.Dir(target), 0755); err != nil {
		return err
	}
	perm := os.FileMode(0644)
	if mode.Perm()&0111 != 0 {
		perm = 0755
	}
	reader, err := entry.Open()
	if err != nil {
		return fmt.Errorf("%w: 无法读取压缩包条目", ErrArchive)
	}
	defer reader.Close()
	file, err := root.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	written, copyErr := io.Copy(file, io.LimitReader(reader, remaining+1))
	closeErr := file.Close()
	if copyErr != nil || closeErr != nil {
		return fmt.Errorf("%w: 解压压缩包失败", ErrArchive)
	}
	if written > remaining {
		return fmt.Errorf("%w: 解压后总大小超过 64MB", ErrArchive)
	}
	*total += written
	return nil
}
