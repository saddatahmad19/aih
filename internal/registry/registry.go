// Package registry loads and manages the tool registry.
package registry

import (
	"bytes"
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/aih-project/aih/pkg/model"
	"github.com/rs/zerolog/log"
)

//go:embed default_registry.toml
var defaultRegistryTOML []byte

// Registry holds the tool definitions and caches availability checks.
type Registry struct {
	mu      sync.RWMutex
	entries map[string]model.RegistryEntry
	status  map[string]model.ToolStatus
	path    string
}

// registryFile mirrors the on-disk TOML structure.
type registryFile struct {
	Tools map[string]model.RegistryEntry `toml:"tools"`
}

// New loads a registry from the given TOML file.
// If path is empty the built-in default registry is used.
func New(path string) (*Registry, error) {
	r := &Registry{
		entries: make(map[string]model.RegistryEntry),
		status:  make(map[string]model.ToolStatus),
		path:    path,
	}

	var data []byte
	if path == "" {
		data = defaultRegistryTOML
	} else {
		var err error
		data, err = os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read registry %s: %w", path, err)
		}
	}

	if err := r.decode(data); err != nil {
		return nil, err
	}
	return r, nil
}

// NewEmpty returns an empty registry (useful as a fallback).
func NewEmpty() *Registry {
	return &Registry{
		entries: make(map[string]model.RegistryEntry),
		status:  make(map[string]model.ToolStatus),
	}
}

func (r *Registry) decode(data []byte) error {
	var f registryFile
	if _, err := toml.NewDecoder(bytes.NewReader(data)).Decode(&f); err != nil {
		return fmt.Errorf("parse registry TOML: %w", err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for alias, entry := range f.Tools {
		r.entries[alias] = entry
	}
	return nil
}

// ValidateAll runs exec.LookPath and an optional --version probe for every
// entry, populating the status map. Runs checks concurrently with a timeout.
func (r *Registry) ValidateAll() {
	r.mu.RLock()
	aliases := make([]string, 0, len(r.entries))
	entries := make(map[string]model.RegistryEntry)
	for alias, e := range r.entries {
		aliases = append(aliases, alias)
		entries[alias] = e
	}
	r.mu.RUnlock()

	var wg sync.WaitGroup
	results := make(chan model.ToolStatus, len(aliases))

	for _, alias := range aliases {
		wg.Add(1)
		go func(alias string, entry model.RegistryEntry) {
			defer wg.Done()
			results <- checkTool(alias, entry)
		}(alias, entries[alias])
	}

	wg.Wait()
	close(results)

	r.mu.Lock()
	defer r.mu.Unlock()
	for status := range results {
		r.status[status.Alias] = status
		if status.Available {
			log.Debug().
				Str("alias", status.Alias).
				Str("path", status.Path).
				Str("version", status.Version).
				Msg("tool available")
		} else {
			log.Warn().
				Str("alias", status.Alias).
				Err(status.Err).
				Msg("tool not found")
		}
	}
}

// checkTool verifies that a single tool entry is executable.
func checkTool(alias string, entry model.RegistryEntry) model.ToolStatus {
	ts := model.ToolStatus{Alias: alias, Entry: entry}
	path, err := exec.LookPath(entry.Command)
	if err != nil {
		ts.Err = err
		return ts
	}
	ts.Available = true
	ts.Path = path

	// Attempt a --version probe with a short timeout.
	out, err := runProbe(path)
	if err == nil && len(out) > 0 {
		// Grab first non-empty line as version string.
		for _, line := range strings.Split(string(out), "\n") {
			line = strings.TrimSpace(line)
			if line != "" {
				ts.Version = line
				break
			}
		}
	}
	return ts
}

// runProbe attempts to run `<command> --version` with a 2-second timeout.
func runProbe(path string) ([]byte, error) {
	cmd := exec.Command(path, "--version")
	cmd.Env = []string{"TERM=dumb"}

	done := make(chan struct{})
	var out []byte
	var err error
	go func() {
		out, err = cmd.Output()
		close(done)
	}()

	select {
	case <-done:
		return out, err
	case <-time.After(2 * time.Second):
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		return nil, fmt.Errorf("version probe timed out")
	}
}

// Get returns the entry for the given alias, or false if not found.
func (r *Registry) Get(alias string) (model.RegistryEntry, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	e, ok := r.entries[alias]
	return e, ok
}

// Status returns the availability check result for an alias.
func (r *Registry) Status(alias string) (model.ToolStatus, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	s, ok := r.status[alias]
	return s, ok
}

// AllStatuses returns a copy of all tool statuses.
func (r *Registry) AllStatuses() []model.ToolStatus {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]model.ToolStatus, 0, len(r.status))
	for _, s := range r.status {
		out = append(out, s)
	}
	return out
}

// Aliases returns the sorted list of all registered aliases.
func (r *Registry) Aliases() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, 0, len(r.entries))
	for alias := range r.entries {
		out = append(out, alias)
	}
	return out
}

// Add registers a new alias (or overwrites an existing one) and optionally
// persists the change to disk.
func (r *Registry) Add(alias string, entry model.RegistryEntry) error {
	r.mu.Lock()
	r.entries[alias] = entry
	r.mu.Unlock()

	// Background-validate the new entry.
	go func() {
		ts := checkTool(alias, entry)
		r.mu.Lock()
		r.status[alias] = ts
		r.mu.Unlock()
	}()

	return r.save()
}

// Remove deletes an alias from the registry.
func (r *Registry) Remove(alias string) error {
	r.mu.Lock()
	delete(r.entries, alias)
	delete(r.status, alias)
	r.mu.Unlock()
	return r.save()
}

// save persists the current registry to r.path (no-op if path is empty).
func (r *Registry) save() error {
	if r.path == "" {
		return nil
	}
	r.mu.RLock()
	f := registryFile{Tools: make(map[string]model.RegistryEntry, len(r.entries))}
	for alias, entry := range r.entries {
		f.Tools[alias] = entry
	}
	r.mu.RUnlock()

	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(f); err != nil {
		return fmt.Errorf("encode registry: %w", err)
	}

	dir := filepath.Dir(r.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(r.path, buf.Bytes(), 0o644)
}
