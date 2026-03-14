package registry

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/aih-project/aih/pkg/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testRegistryTOML = `
[tools.shell]
command     = "bash"
args        = []
env         = []
cwd         = "~"
type        = "shell"
description = "Bash shell"

[tools.mytool]
command     = "mytool-cmd"
args        = ["--flag"]
env         = ["FOO=bar"]
cwd         = "/tmp"
type        = "ai"
description = "Test tool"
`

func writeTemp(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "registry.toml")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	return path
}

func TestNew_EmptyPath_UsesDefaults(t *testing.T) {
	r, err := New("")
	require.NoError(t, err)
	aliases := r.Aliases()
	assert.NotEmpty(t, aliases)
}

func TestNew_ValidFile(t *testing.T) {
	path := writeTemp(t, testRegistryTOML)
	r, err := New(path)
	require.NoError(t, err)

	entry, ok := r.Get("shell")
	require.True(t, ok)
	assert.Equal(t, "bash", entry.Command)

	entry, ok = r.Get("mytool")
	require.True(t, ok)
	assert.Equal(t, "mytool-cmd", entry.Command)
	assert.Equal(t, []string{"--flag"}, entry.Args)
}

func TestNew_MissingFile_ReturnsError(t *testing.T) {
	_, err := New("/nonexistent/path/to/registry.toml")
	assert.Error(t, err)
}

func TestGet_UnknownAlias(t *testing.T) {
	r := NewEmpty()
	_, ok := r.Get("nonexistent")
	assert.False(t, ok)
}

func TestAdd_And_Get(t *testing.T) {
	r := NewEmpty()
	// Disable persistence.
	require.NoError(t, r.Add("newtool", model.RegistryEntry{Command: "newtool-cmd"}))

	entry, ok := r.Get("newtool")
	require.True(t, ok)
	assert.Equal(t, "newtool-cmd", entry.Command)
}

func TestRemove(t *testing.T) {
	path := writeTemp(t, testRegistryTOML)
	r, err := New(path)
	require.NoError(t, err)
	r.path = "" // disable persistence

	require.NoError(t, r.Remove("shell"))
	_, ok := r.Get("shell")
	assert.False(t, ok)
}

func TestAliases_Count(t *testing.T) {
	path := writeTemp(t, testRegistryTOML)
	r, err := New(path)
	require.NoError(t, err)

	aliases := r.Aliases()
	assert.Len(t, aliases, 2)
}

func TestSave_RoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "registry.toml")

	r := NewEmpty()
	r.path = path
	require.NoError(t, r.Add("roundtrip", model.RegistryEntry{Command: "echo"}))

	r2, err := New(path)
	require.NoError(t, err)
	entry, ok := r2.Get("roundtrip")
	require.True(t, ok)
	assert.Equal(t, "echo", entry.Command)
}

func TestAllStatuses_EmptyBeforeValidation(t *testing.T) {
	r := NewEmpty()
	assert.Empty(t, r.AllStatuses())
}
