package persistence

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/aih-project/aih/pkg/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSaveLoad_RoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "workspace.toml")

	ws := model.WorkspaceSpec{
		ActiveTab: 1,
		Tabs: []*model.TabSpec{
			{
				ID:   "tab-1",
				Name: "main",
				Panes: []*model.PaneSpec{
					{ID: "pane-1", Alias: "shell"},
					{ID: "pane-2", Alias: "gemini"},
				},
			},
			{
				ID:    "tab-2",
				Name:  "secondary",
				Panes: []*model.PaneSpec{},
			},
		},
	}

	require.NoError(t, Save(path, ws))

	loaded, err := Load(path)
	require.NoError(t, err)
	require.NotNil(t, loaded)

	assert.Equal(t, ws.ActiveTab, loaded.ActiveTab)
	require.Len(t, loaded.Tabs, 2)
	assert.Equal(t, "main", loaded.Tabs[0].Name)
	assert.Equal(t, "secondary", loaded.Tabs[1].Name)
	require.Len(t, loaded.Tabs[0].Panes, 2)
	assert.Equal(t, "shell", loaded.Tabs[0].Panes[0].Alias)
	assert.Equal(t, "gemini", loaded.Tabs[0].Panes[1].Alias)
}

func TestLoad_MissingFile_ReturnsNil(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nonexistent.toml")

	ws, err := Load(path)
	require.NoError(t, err)
	assert.Nil(t, ws, "missing file should return (nil, nil)")
}

func TestLoad_InvalidTOML_ReturnsError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.toml")
	require.NoError(t, os.WriteFile(path, []byte("!!! not toml ]["), 0o644))

	_, err := Load(path)
	assert.Error(t, err)
}

func TestLoad_WrongVersion_ReturnsNil(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "old.toml")

	// Write a file with a different version number.
	content := `version = 99
saved_at = 2024-01-01T00:00:00Z
[workspace]
active_tab = 0
`
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))

	ws, err := Load(path)
	require.NoError(t, err)
	assert.Nil(t, ws, "version mismatch should return (nil, nil)")
}

func TestSave_CreatesParentDirectory(t *testing.T) {
	dir := t.TempDir()
	// Use a nested path that doesn't exist yet.
	path := filepath.Join(dir, "nested", "dir", "workspace.toml")

	ws := model.WorkspaceSpec{}
	require.NoError(t, Save(path, ws))

	_, err := os.Stat(path)
	assert.NoError(t, err, "file should have been created")
}

func TestSave_IsAtomic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "workspace.toml")

	// Save twice; second save should overwrite cleanly.
	ws1 := model.WorkspaceSpec{ActiveTab: 0}
	ws2 := model.WorkspaceSpec{ActiveTab: 3}

	require.NoError(t, Save(path, ws1))
	require.NoError(t, Save(path, ws2))

	loaded, err := Load(path)
	require.NoError(t, err)
	require.NotNil(t, loaded)
	assert.Equal(t, 3, loaded.ActiveTab)
}

func TestDefaultPath_NotEmpty(t *testing.T) {
	path := DefaultPath()
	assert.NotEmpty(t, path)
}

func TestDefaultRegistryPath_NotEmpty(t *testing.T) {
	path := DefaultRegistryPath()
	assert.NotEmpty(t, path)
}
