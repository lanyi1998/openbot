package skills

import (
	"os"
	"path/filepath"
	"strings"
)

// SharedDir resolves the shared Skill directory for the current deployment.
func SharedDir() string {
	if dir := strings.TrimSpace(os.Getenv("OPENBOT_SKILLS_DIR")); dir != "" {
		return dir
	}
	if info, err := os.Stat("/app/skills/shared"); err == nil && info.IsDir() {
		return "/app/skills/shared"
	}
	return filepath.Join("data", "skills", "shared")
}

// DisabledDir keeps Skills hidden from Bots. It must stay outside the shared
// directory, because that directory is mounted read-only into Bot containers.
func DisabledDir() string {
	if dir := strings.TrimSpace(os.Getenv("OPENBOT_SKILLS_DISABLED_DIR")); dir != "" {
		return dir
	}
	if info, err := os.Stat("/app/data"); err == nil && info.IsDir() {
		return "/app/data/skills/disabled"
	}
	return filepath.Join("data", "skills", "disabled")
}
