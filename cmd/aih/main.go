// Command aih is a terminal workspace that multiplexes AI CLI tools and shell
// sessions into a single PTY-backed TUI, driven by tview + tcell.
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/aih-project/aih/internal/app"
)

func main() {
	cfg := app.Config{
		ConfigDir: defaultConfigDir(),
		Debug:     os.Getenv("AIH_DEBUG") == "1",
	}

	// Allow overrides via environment variables (useful in CI/tests).
	if p := os.Getenv("AIH_REGISTRY"); p != "" {
		cfg.RegistryPath = p
	}
	if p := os.Getenv("AIH_WORKSPACE"); p != "" {
		cfg.WorkspacePath = p
	}
	if p := os.Getenv("AIH_LOG"); p != "" {
		cfg.LogFile = p
	}

	// Parse minimal CLI flags manually to avoid adding cobra dependency in main.
	for i, arg := range os.Args[1:] {
		switch arg {
		case "--debug", "-d":
			cfg.Debug = true
		case "--registry", "-r":
			if i+2 < len(os.Args) {
				cfg.RegistryPath = os.Args[i+2]
			}
		case "--help", "-h":
			printUsage()
			os.Exit(0)
		case "--version", "-v":
			fmt.Println("aih version " + version())
			os.Exit(0)
		}
	}

	a, err := app.New(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "aih: init failed: %v\n", err)
		os.Exit(1)
	}

	if err := a.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "aih: %v\n", err)
		os.Exit(1)
	}
}

func defaultConfigDir() string {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		cfgDir = filepath.Join(os.Getenv("HOME"), ".config")
	}
	return filepath.Join(cfgDir, "aih")
}

func version() string {
	// Injected at build time via -ldflags "-X main.Version=…"
	if Version != "" {
		return Version
	}
	return "dev"
}

// Version is set by goreleaser via ldflags.
var Version string

func printUsage() {
	fmt.Print(`aih — AI/shell workspace TUI

Usage:
  aih [flags]

Flags:
  -d, --debug           Enable debug logging (logs to ~/.config/aih/aih.log)
  -r, --registry PATH   Override registry file path
  -h, --help            Show this help message
  -v, --version         Print version and exit

Environment variables:
  AIH_DEBUG=1           Equivalent to --debug
  AIH_REGISTRY=PATH     Override registry file path
  AIH_WORKSPACE=PATH    Override workspace save path
  AIH_LOG=PATH          Write logs to this file instead of the default

Runtime commands (type in the bottom input bar):
  /start <alias>        Launch a tool in the current pane
  /add <dir> <alias>    Split pane (left|right|up|down) and launch tool
  /new-tab              Open a new tab
  /close-pane           Close the active pane
  /registry list        Show available tools
  /help                 Full command reference
  !<shell-cmd>          Run a shell command; output shown in a transient pane
  <plain text>          Forward input to the active pane's PTY

Keybindings:
  Alt+←/→/↑/↓          Navigate between panes
  Alt+[ / Alt+]         Switch tabs
  Ctrl+S                Save workspace
  Ctrl+Q                Quit

Registry file: ~/.config/aih/registry.toml
`)
}
