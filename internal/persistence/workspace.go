// Package persistence handles saving and loading workspace state.
package persistence

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/aih-project/aih/pkg/model"
	"github.com/rs/zerolog/log"
)

// workspaceFile mirrors the on-disk format with metadata.
type workspaceFile struct {
	Version   int                 `toml:"version"`
	SavedAt   time.Time           `toml:"saved_at"`
	Workspace model.WorkspaceSpec `toml:"workspace"`
}

const currentVersion = 1

// Save writes the workspace to the given path.
func Save(path string, ws model.WorkspaceSpec) error {
	f := workspaceFile{
		Version:   currentVersion,
		SavedAt:   time.Now(),
		Workspace: ws,
	}

	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(f); err != nil {
		return fmt.Errorf("encode workspace: %w", err)
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create workspace dir %s: %w", dir, err)
	}

	// Write atomically via a temp file.
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, buf.Bytes(), 0o644); err != nil {
		return fmt.Errorf("write workspace: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("rename workspace: %w", err)
	}

	log.Debug().Str("path", path).Msg("workspace saved")
	return nil
}

// Load reads a workspace from the given path.
// Returns (nil, nil) if the file does not exist.
func Load(path string) (*model.WorkspaceSpec, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read workspace %s: %w", path, err)
	}

	var f workspaceFile
	if _, err := toml.NewDecoder(bytes.NewReader(data)).Decode(&f); err != nil {
		return nil, fmt.Errorf("decode workspace %s: %w", path, err)
	}

	if f.Version != currentVersion {
		log.Warn().
			Int("file_version", f.Version).
			Int("expected", currentVersion).
			Msg("workspace version mismatch; ignoring saved workspace")
		return nil, nil
	}

	return &f.Workspace, nil
}

// DefaultPath returns the platform-appropriate workspace file path.
func DefaultPath() string {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		cfgDir = filepath.Join(os.Getenv("HOME"), ".config")
	}
	return filepath.Join(cfgDir, "aih", "workspace.toml")
}

// DefaultRegistryPath returns the default registry file path.
func DefaultRegistryPath() string {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		cfgDir = filepath.Join(os.Getenv("HOME"), ".config")
	}
	return filepath.Join(cfgDir, "aih", "registry.toml")
}
