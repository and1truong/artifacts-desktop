package agent

import (
	"fmt"
	"path/filepath"
	"strings"

	"devtools/core/config"
)

// ConfigName is the optional config file of the data directory
// (docs/artifacts/00-overview.md §4).
const ConfigName = "config.yaml"

// LoadOptions reads config.yaml in the data directory dir. A missing file or
// key leaves the default. An unknown key is an error, and so is a claude_path
// that is neither absolute nor starts with ~/.
func LoadOptions(dir string, home func() (string, error)) (Options, error) {
	path := filepath.Join(dir, ConfigName)
	var file struct {
		ClaudePath string `yaml:"claude_path"`
		AgentModel string `yaml:"agent_model"`
	}
	if err := config.ReadStrict(path, &file); err != nil {
		return Options{}, fmt.Errorf("config file %s: %w", path, err)
	}
	claude, err := config.UserPath("claude_path", file.ClaudePath, home)
	if err != nil {
		return Options{}, fmt.Errorf("config file %s: %w", path, err)
	}
	return Options{ClaudePath: claude, Model: strings.TrimSpace(file.AgentModel)}, nil
}
