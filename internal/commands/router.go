// Package commands handles parsing and dispatching of user input.
//
// Three input modes:
//   /command [args...]  — control command; dispatched to registered handlers
//   !shell-cmd          — one-shot subprocess; output shown in transient pane
//   anything else       — raw bytes forwarded to the active pane's PTY
package commands

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
	"unicode"

	"github.com/aih-project/aih/internal/registry"
	"github.com/aih-project/aih/pkg/model"
	"github.com/rs/zerolog/log"
)

// Workspace is the interface the router uses to manipulate the UI.
// Implemented by ui.WorkspaceUI; using an interface keeps commands
// independent of the ui package.
type Workspace interface {
	ActivePaneID() string
	SendToActive(data []byte)
	StartPane(alias string, entry model.RegistryEntry) error
	AddPane(dir model.SplitDir, alias string, entry model.RegistryEntry) error
	NewTab() error
	CloseActivePane() error
	CloseActiveTab() error
	ShowMessage(text string)
	ShowTransientOutput(title, content string)
	ListPanes() []PaneInfo
	FocusPane(id string) error
	SwapPanes(a, b string) error
	SetTitle(paneID, title string)
}

// PaneInfo carries summary display data for /focus and similar commands.
type PaneInfo struct {
	ID       string
	ToolName string
	State    model.SessionState
}

// Router dispatches user input to the appropriate handler.
type Router struct {
	reg       *registry.Registry
	workspace Workspace
	handlers  map[string]HandlerFunc
}

// HandlerFunc is the signature for a /command handler.
// args is the tokenised argument list (the command name is excluded).
type HandlerFunc func(args []string) error

// NewRouter creates a Router backed by the given registry.
// Call SetWorkspace before any input is dispatched.
func NewRouter(reg *registry.Registry) *Router {
	r := &Router{
		reg:      reg,
		handlers: make(map[string]HandlerFunc),
	}
	r.registerDefaults()
	return r
}

// SetWorkspace injects the workspace after the UI is constructed.
func (r *Router) SetWorkspace(ws Workspace) {
	r.workspace = ws
}

// ----------------------------------------------------------------------------
// Public entry point
// ----------------------------------------------------------------------------

// Handle is the main dispatch function. raw is the text the user submitted
// from the input bar (without trailing newline).
func (r *Router) Handle(raw string) {
	if raw == "" {
		return
	}
	switch {
	case strings.HasPrefix(raw, "/"):
		r.handleControl(raw[1:])
	case strings.HasPrefix(raw, "!"):
		r.handleShell(raw[1:])
	default:
		r.handlePassthrough(raw)
	}
}

// ----------------------------------------------------------------------------
// /command dispatch
// ----------------------------------------------------------------------------

func (r *Router) handleControl(text string) {
	tokens := tokenise(text)
	if len(tokens) == 0 {
		return
	}
	cmd := strings.ToLower(tokens[0])
	args := tokens[1:]

	handler, ok := r.handlers[cmd]
	if !ok {
		r.notify(fmt.Sprintf("[red]unknown command:[white] /%s  (try /help)", cmd))
		return
	}
	if err := handler(args); err != nil {
		r.notify(fmt.Sprintf("[red]error:[white] %v", err))
	}
}

// RegisterHandler adds (or replaces) a handler for a /command name.
func (r *Router) RegisterHandler(name string, fn HandlerFunc) {
	r.handlers[strings.ToLower(name)] = fn
}

// ----------------------------------------------------------------------------
// ! shell execution
// ----------------------------------------------------------------------------

func (r *Router) handleShell(cmdline string) {
	cmdline = strings.TrimSpace(cmdline)
	if cmdline == "" {
		return
	}

	log.Debug().Str("cmd", cmdline).Msg("running shell command")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "sh", "-c", cmdline)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf

	if err := cmd.Run(); err != nil {
		buf.WriteString("\n[exit error: " + err.Error() + "]")
	}

	output := buf.String()
	if output == "" {
		output = "(no output)"
	}
	r.workspace.ShowTransientOutput("! "+cmdline, output)
}

// ----------------------------------------------------------------------------
// plain text passthrough
// ----------------------------------------------------------------------------

func (r *Router) handlePassthrough(text string) {
	if r.workspace == nil {
		return
	}
	r.workspace.SendToActive([]byte(text + "\r"))
}

// ----------------------------------------------------------------------------
// Built-in command handlers
// ----------------------------------------------------------------------------

func (r *Router) registerDefaults() {
	r.handlers["help"] = r.cmdHelp
	r.handlers["start"] = r.cmdStart
	r.handlers["add"] = r.cmdAdd
	r.handlers["new-tab"] = r.cmdNewTab
	r.handlers["close-pane"] = r.cmdClosePane
	r.handlers["close-tab"] = r.cmdCloseTab
	r.handlers["kill"] = r.cmdClosePane // alias
	r.handlers["focus"] = r.cmdFocus
	r.handlers["swap"] = r.cmdSwap
	r.handlers["registry"] = r.cmdRegistry
	r.handlers["ls"] = r.cmdList
	r.handlers["list"] = r.cmdList
}

// /help
func (r *Router) cmdHelp(_ []string) error {
	msg := strings.Join([]string{
		"[yellow]aih command reference[-]",
		"",
		"  [green]/start <alias>[white]              Launch tool in current pane",
		"  [green]/add <left|right|up|down> <alias>[white]  Split and launch tool",
		"  [green]/new-tab[white]                    Open a new tab",
		"  [green]/close-pane[white]                 Close active pane",
		"  [green]/close-tab[white]                  Close active tab",
		"  [green]/focus <pane-id>[white]             Focus pane by ID",
		"  [green]/swap <id1> <id2>[white]            Swap two panes",
		"  [green]/registry list[white]               List registered tools",
		"  [green]/registry add <alias> <cmd>[white]  Add a tool to the registry",
		"  [green]/registry remove <alias>[white]     Remove a tool",
		"  [green]/ls[white]                          List active panes",
		"  [green]/help[white]                        Show this message",
		"",
		"  [cyan]!<shell-cmd>[white]   Run a shell command (output in transient pane)",
		"  [cyan]<plain text>[white]   Forward input to the active pane's PTY",
		"",
		"Keyboard shortcuts:",
		"  Alt+←/→/↑/↓  Navigate panes",
		"  Alt+[/]       Previous/next tab",
		"  Ctrl+S        Save workspace",
		"  Ctrl+Q        Quit",
	}, "\n")
	r.workspace.ShowTransientOutput("Help", msg)
	return nil
}

// /start <alias> [-- <extra-args>...]
func (r *Router) cmdStart(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: /start <alias>")
	}
	alias := args[0]
	entry, ok := r.reg.Get(alias)
	if !ok {
		return fmt.Errorf("unknown alias %q — use /registry list to see available tools", alias)
	}
	return r.workspace.StartPane(alias, entry)
}

// /add <dir> <alias>
func (r *Router) cmdAdd(args []string) error {
	if len(args) < 2 {
		return fmt.Errorf("usage: /add <left|right|up|down> <alias>")
	}
	dir, err := parseSplitDir(args[0])
	if err != nil {
		return err
	}
	alias := args[1]
	entry, ok := r.reg.Get(alias)
	if !ok {
		return fmt.Errorf("unknown alias %q", alias)
	}
	return r.workspace.AddPane(dir, alias, entry)
}

// /new-tab
func (r *Router) cmdNewTab(_ []string) error {
	return r.workspace.NewTab()
}

// /close-pane
func (r *Router) cmdClosePane(_ []string) error {
	return r.workspace.CloseActivePane()
}

// /close-tab
func (r *Router) cmdCloseTab(_ []string) error {
	return r.workspace.CloseActiveTab()
}

// /focus <pane-id>
func (r *Router) cmdFocus(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: /focus <pane-id>")
	}
	return r.workspace.FocusPane(args[0])
}

// /swap <id1> <id2>
func (r *Router) cmdSwap(args []string) error {
	if len(args) < 2 {
		return fmt.Errorf("usage: /swap <pane-id-1> <pane-id-2>")
	}
	return r.workspace.SwapPanes(args[0], args[1])
}

// /ls
func (r *Router) cmdList(_ []string) error {
	panes := r.workspace.ListPanes()
	var sb strings.Builder
	sb.WriteString("[yellow]Active panes[-]\n\n")
	if len(panes) == 0 {
		sb.WriteString("  (none)\n")
	}
	for _, p := range panes {
		stateColor := "[green]"
		if p.State == model.StateCrashed {
			stateColor = "[red]"
		} else if p.State == model.StateStopped {
			stateColor = "[gray]"
		}
		fmt.Fprintf(&sb, "  %s  %s%-10s[-]  %s\n",
			p.ID[:8], stateColor, p.State, p.ToolName)
	}
	r.workspace.ShowTransientOutput("Panes", sb.String())
	return nil
}

// /registry list | add <alias> <command> [args...] | remove <alias>
func (r *Router) cmdRegistry(args []string) error {
	if len(args) == 0 {
		args = []string{"list"}
	}
	switch args[0] {
	case "list":
		return r.regList()
	case "add":
		if len(args) < 3 {
			return fmt.Errorf("usage: /registry add <alias> <command> [args...]")
		}
		alias := args[1]
		entry := model.RegistryEntry{
			Command: args[2],
			Args:    args[3:],
		}
		if err := r.reg.Add(alias, entry); err != nil {
			return err
		}
		r.notify(fmt.Sprintf("[green]registered[white] alias %q → %s", alias, entry.Command))
		return nil
	case "remove":
		if len(args) < 2 {
			return fmt.Errorf("usage: /registry remove <alias>")
		}
		if err := r.reg.Remove(args[1]); err != nil {
			return err
		}
		r.notify(fmt.Sprintf("[green]removed[white] alias %q", args[1]))
		return nil
	default:
		return fmt.Errorf("unknown registry sub-command %q", args[0])
	}
}

func (r *Router) regList() error {
	statuses := r.reg.AllStatuses()
	var sb strings.Builder
	sb.WriteString("[yellow]Tool Registry[-]\n\n")
	if len(statuses) == 0 {
		sb.WriteString("  (empty registry)\n")
	}
	for _, s := range statuses {
		avail := "[green]✓[-]"
		detail := s.Path
		if !s.Available {
			avail = "[red]✗[-]"
			detail = "not found"
		}
		fmt.Fprintf(&sb, "  %s  %-16s  %s", avail, s.Alias, s.Entry.Command)
		if detail != "" {
			fmt.Fprintf(&sb, "  [gray](%s)[-]", detail)
		}
		if s.Version != "" {
			fmt.Fprintf(&sb, "  [blue]%s[-]", truncate(s.Version, 40))
		}
		sb.WriteString("\n")
	}
	r.workspace.ShowTransientOutput("Registry", sb.String())
	return nil
}

// ----------------------------------------------------------------------------
// Helpers
// ----------------------------------------------------------------------------

func (r *Router) notify(msg string) {
	if r.workspace != nil {
		r.workspace.ShowMessage(msg)
	}
}

// tokenise splits a command line into tokens, respecting single/double quotes.
func tokenise(s string) []string {
	var tokens []string
	var cur strings.Builder
	inSingle := false
	inDouble := false

	for _, ch := range s {
		switch {
		case ch == '\'' && !inDouble:
			inSingle = !inSingle
		case ch == '"' && !inSingle:
			inDouble = !inDouble
		case unicode.IsSpace(ch) && !inSingle && !inDouble:
			if cur.Len() > 0 {
				tokens = append(tokens, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(ch)
		}
	}
	if cur.Len() > 0 {
		tokens = append(tokens, cur.String())
	}
	return tokens
}

func parseSplitDir(s string) (model.SplitDir, error) {
	switch strings.ToLower(s) {
	case "left":
		return model.SplitLeft, nil
	case "right":
		return model.SplitRight, nil
	case "up":
		return model.SplitUp, nil
	case "down":
		return model.SplitDown, nil
	default:
		return 0, fmt.Errorf("invalid split direction %q; expected left|right|up|down", s)
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "…"
}
