// Package model defines the shared data types used across the application.
package model

import "time"

// SessionState represents the lifecycle state of a PTY session.
type SessionState int

const (
	StateStarting SessionState = iota
	StateRunning
	StateStopped
	StateCrashed
)

func (s SessionState) String() string {
	switch s {
	case StateStarting:
		return "starting"
	case StateRunning:
		return "running"
	case StateStopped:
		return "stopped"
	case StateCrashed:
		return "crashed"
	default:
		return "unknown"
	}
}

// RegistryEntry describes a tool that can be launched as a PTY session.
type RegistryEntry struct {
	// Command is the executable name or path.
	Command string `toml:"command"`
	// Args are default arguments passed to the command.
	Args []string `toml:"args"`
	// Env contains additional environment variables (KEY=VALUE format).
	Env []string `toml:"env"`
	// CWD is the working directory for the command. "~" is expanded.
	CWD string `toml:"cwd"`
	// Type is an optional classifier (e.g. "ai", "shell", "dev").
	Type string `toml:"type"`
	// Description is a human-readable summary shown in the UI.
	Description string `toml:"description"`
}

// ToolStatus captures the result of a startup availability check.
type ToolStatus struct {
	Alias     string
	Entry     RegistryEntry
	Available bool
	Path      string
	Version   string
	Err       error
}

// SplitDir describes how a pane is split relative to its sibling.
type SplitDir int

const (
	SplitLeft  SplitDir = iota // add pane to the left  of current
	SplitRight                 // add pane to the right of current
	SplitUp                    // add pane above current
	SplitDown                  // add pane below current
)

// PaneSpec is the serialisable descriptor of a pane (used in workspace files).
type PaneSpec struct {
	ID    string `toml:"id"`
	Alias string `toml:"alias"` // registry alias
	CWD   string `toml:"cwd"`
}

// TabSpec is the serialisable descriptor of a tab.
type TabSpec struct {
	ID    string      `toml:"id"`
	Name  string      `toml:"name"`
	Panes []*PaneSpec `toml:"panes"`
}

// WorkspaceSpec is the full serialisable workspace.
type WorkspaceSpec struct {
	ActiveTab int        `toml:"active_tab"`
	Tabs      []*TabSpec `toml:"tabs"`
}

// SessionMeta carries runtime metadata about a live session.
type SessionMeta struct {
	ID        string
	ToolName  string
	Alias     string
	PID       int
	StartTime time.Time
	State     SessionState
	CWD       string
}

// EventKind identifies the category of an application event.
type EventKind int

const (
	EventPaneOutput  EventKind = iota // PTY produced new output
	EventPaneExit                     // PTY process exited
	EventPaneResize                   // terminal was resized
	EventCommandDone                  // a /command or !command completed
	EventRegistryMod                  // registry was modified at runtime
)

// Event is the generic envelope sent on the application event bus.
type Event struct {
	Kind    EventKind
	PaneID  string
	Payload any
}

// ExitPayload carries the exit code from a finished session.
type ExitPayload struct {
	Code int
}

// CommandResultPayload carries the stdout/stderr of a ! command.
type CommandResultPayload struct {
	Command string
	Output  string
	Err     error
}
