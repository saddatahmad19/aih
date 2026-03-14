// Package app wires together all subsystems and owns the application lifecycle.
package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/aih-project/aih/internal/commands"
	"github.com/aih-project/aih/internal/keymap"
	"github.com/aih-project/aih/internal/persistence"
	"github.com/aih-project/aih/internal/registry"
	"github.com/aih-project/aih/internal/ui"
	"github.com/aih-project/aih/pkg/model"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

// Config holds all startup configuration.
type Config struct {
	// ConfigDir is the base ~/.config/aih directory.
	ConfigDir string
	// RegistryPath overrides the default registry file location.
	RegistryPath string
	// WorkspacePath overrides the default workspace file location.
	WorkspacePath string
	// Debug enables verbose debug logging.
	Debug bool
	// LogFile writes logs to this path (defaults to stderr if empty).
	LogFile string
}

// App owns and coordinates all application subsystems.
type App struct {
	cfg       Config
	reg       *registry.Registry
	router    *commands.Router
	workspace *ui.WorkspaceUI
	keymap    *keymap.Keymap
}

// New creates a fully wired application instance but does NOT start the event
// loop. Callers should call Run() to display the UI.
func New(cfg Config) (*App, error) {
	setupLogging(cfg)

	log.Info().Str("config_dir", cfg.ConfigDir).Msg("starting aih")

	// ── Registry ─────────────────────────────────────────────────────────────
	regPath := cfg.RegistryPath
	if regPath == "" {
		regPath = persistence.DefaultRegistryPath()
	}
	reg, err := registry.New(registryPath(regPath))
	if err != nil {
		log.Warn().Err(err).Msg("failed to load registry; using built-in defaults")
		reg = registry.NewEmpty()
	}

	// ── Key bindings ─────────────────────────────────────────────────────────
	km := keymap.Default()

	// ── Command router (needs workspace injected after UI is created) ─────────
	router := commands.NewRouter(reg)

	// ── Workspace UI ─────────────────────────────────────────────────────────
	// We create a commandsAdapter that satisfies commands.Workspace using the
	// WorkspaceUI methods.
	wsUI := ui.NewWorkspaceUI(router, km)

	// Inject the workspace adapter back into the router.
	adapter := &workspaceAdapter{ui: wsUI, reg: reg}
	router.SetWorkspace(adapter)

	// Save callback (Ctrl+S).
	wsPath := cfg.WorkspacePath
	if wsPath == "" {
		wsPath = persistence.DefaultPath()
	}
	wsUI.SetOnSave(func() error {
		spec := buildWorkspaceSpec(wsUI)
		return persistence.Save(wsPath, spec)
	})

	a := &App{
		cfg:       cfg,
		reg:       reg,
		router:    router,
		workspace: wsUI,
		keymap:    km,
	}

	return a, nil
}

// Run starts the registry validation and the tview event loop.
// This blocks until the user quits.
func (a *App) Run() error {
	// Validate tools concurrently (non-blocking relative to UI start).
	go func() {
		a.reg.ValidateAll()
		summary := buildValidationSummary(a.reg)
		a.workspace.ShowMessage(summary)
	}()

	return a.workspace.Run()
}

// Stop halts the application.
func (a *App) Stop() {
	a.workspace.Stop()
}

// ----------------------------------------------------------------------------
// workspaceAdapter — bridges commands.Workspace to ui.WorkspaceUI
// ----------------------------------------------------------------------------

// workspaceAdapter satisfies the commands.Workspace interface.
type workspaceAdapter struct {
	ui  *ui.WorkspaceUI
	reg *registry.Registry
}

func (a *workspaceAdapter) ActivePaneID() string { return a.ui.ActivePaneID() }

func (a *workspaceAdapter) SendToActive(data []byte) { a.ui.SendToActive(data) }

func (a *workspaceAdapter) StartPane(alias string, entry model.RegistryEntry) error {
	return a.ui.StartPane(alias, entry)
}

func (a *workspaceAdapter) AddPane(dir model.SplitDir, alias string, entry model.RegistryEntry) error {
	return a.ui.AddPane(dir, alias, entry)
}

func (a *workspaceAdapter) NewTab() error  { return a.ui.NewTab() }

func (a *workspaceAdapter) CloseActivePane() error { return a.ui.CloseActivePane() }

func (a *workspaceAdapter) CloseActiveTab() error { return a.ui.CloseActiveTab() }

func (a *workspaceAdapter) ShowMessage(text string) { a.ui.ShowMessage(text) }

func (a *workspaceAdapter) ShowTransientOutput(title, content string) {
	a.ui.ShowTransientOutput(title, content)
}

func (a *workspaceAdapter) ListPanes() []commands.PaneInfo {
	list := a.ui.ListActivePanes()
	out := make([]commands.PaneInfo, len(list))
	for i, p := range list {
		out[i] = commands.PaneInfo{
			ID:       p.ID,
			ToolName: p.ToolName,
			State:    p.State,
		}
	}
	return out
}

func (a *workspaceAdapter) FocusPane(id string) error { return a.ui.FocusPane(id) }

func (a *workspaceAdapter) SwapPanes(x, y string) error { return a.ui.SwapPanes(x, y) }

func (a *workspaceAdapter) SetTitle(paneID, title string) { a.ui.SetTitle(paneID, title) }

// ----------------------------------------------------------------------------
// Helpers
// ----------------------------------------------------------------------------

func setupLogging(cfg Config) {
	level := zerolog.InfoLevel
	if cfg.Debug {
		level = zerolog.DebugLevel
	}
	zerolog.SetGlobalLevel(level)

	if cfg.LogFile != "" {
		f, err := os.OpenFile(cfg.LogFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err == nil {
			log.Logger = zerolog.New(f).With().Timestamp().Logger()
			return
		}
	}
	// Default: write to a file in the config dir so it doesn't pollute stdout.
	logPath := filepath.Join(cfg.ConfigDir, "aih.log")
	_ = os.MkdirAll(cfg.ConfigDir, 0o755)
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		log.Logger = zerolog.Nop()
		return
	}
	log.Logger = zerolog.New(f).With().Timestamp().Logger()
}

func registryPath(path string) string {
	if path == "" {
		return ""
	}
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return "" // fall back to embedded defaults
	}
	return path
}

func buildValidationSummary(reg *registry.Registry) string {
	statuses := reg.AllStatuses()
	ok, missing := 0, 0
	for _, s := range statuses {
		if s.Available {
			ok++
		} else {
			missing++
		}
	}
	if missing == 0 {
		return fmt.Sprintf("[green]registry: %d tools available[-]", ok)
	}
	return fmt.Sprintf("[yellow]registry: %d available, %d missing (use /registry list)[-]", ok, missing)
}

func buildWorkspaceSpec(wsUI *ui.WorkspaceUI) model.WorkspaceSpec {
	// Minimal snapshot: list of active pane aliases.
	panes := wsUI.ListActivePanes()
	var specs []*model.PaneSpec
	for _, p := range panes {
		specs = append(specs, &model.PaneSpec{
			ID:    p.ID,
			Alias: strings.ToLower(p.ToolName),
		})
	}
	return model.WorkspaceSpec{
		Tabs: []*model.TabSpec{
			{ID: "main", Name: "main", Panes: specs},
		},
	}
}
