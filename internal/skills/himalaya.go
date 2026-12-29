package skills

import (
	_ "embed"
	"errors"
	"os"
	"path/filepath"
)

//go:embed himalaya/SKILL.md
var himalayaSkill string

// InstallHimalaya seeds the shared store once so later admin deletions stick.
func InstallHimalaya() error {
	shared := Store{Path: SharedDir()}
	marker := filepath.Join(shared.Path, ".himalaya-installed")
	if _, err := os.Lstat(marker); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	_, err := os.Lstat(filepath.Join(DisabledDir(), "himalaya"))
	if errors.Is(err, os.ErrNotExist) {
		if err := shared.Create("himalaya", himalayaSkill); err != nil && !errors.Is(err, ErrConflict) {
			return err
		}
	} else if err != nil {
		return err
	} else if err := os.MkdirAll(shared.Path, 0755); err != nil {
		return err
	}
	return os.WriteFile(marker, nil, 0644)
}
