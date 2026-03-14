// Package ui contains all tview-based user interface components.
package ui

import (
	"fmt"
	"strings"
	"sync"

	"github.com/aih-project/aih/internal/keymap"
	internalPty "github.com/aih-project/aih/internal/pty"
	"github.com/aih-project/aih/pkg/model"
	"github.com/gdamore/tcell/v2"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"github.com/rivo/tview"
)

// ----------------------------------------------------------------------------
// Layout tree — binary split tree whose leaves are PanePrimitives
// ----------------------------------------------------------------------------

// layoutNode is either a leaf (pane) or a split.
type layoutNode struct {
	id     string
	pane   *PanePrimitive // non-nil for leaves
	split  *splitNode     // non-nil for internal nodes
	parent *splitNode
}

type splitNode struct {
	dir    int // tview.FlexRow or tview.FlexColumn
	flex   *tview.Flex
	first  *layoutNode
	second *layoutNode
}

// ----------------------------------------------------------------------------
// Tab
// ----------------------------------------------------------------------------

type tab struct {
	id    string
	name  string
	root  *layoutNode
	focus *layoutNode // currently focused leaf
}

func newTab(name string) *tab {
	// Create an empty placeholder pane.
	id := uuid.New().String()
	placeholder := tview.NewBox().
		SetBorder(true).
		SetTitle(" empty — /start <alias> to launch a tool ").
		SetBorderColor(tcell.ColorGray)

	// Wrap placeholder in a minimal flex so it fills space.
	flex := tview.NewFlex().AddItem(placeholder, 0, 1, false)
	sp := &splitNode{dir: tview.FlexColumn, flex: flex, first: nil, second: nil}
	root := &layoutNode{id: id, split: sp}
	return &tab{
		id:   uuid.New().String(),
		name: name,
		root: root,
	}
}

// ----------------------------------------------------------------------------
// Commander interface (subset of commands.Router)
// ----------------------------------------------------------------------------

// Commander dispatches user input; WorkspaceUI calls it via InputBar.
type Commander interface {
	Handle(raw string)
}

// ----------------------------------------------------------------------------
// WorkspaceUI
// ----------------------------------------------------------------------------

// WorkspaceUI is the top-level tview component that owns the application.
// It implements the commands.Workspace interface so the command router can
// manipulate tabs and panes without importing the ui package.
type WorkspaceUI struct {
	mu sync.Mutex

	app      *tview.Application
	root     *tview.Flex // outermost layout: [tabBar | content | statusBar | inputBar]
	pages    *tview.Pages
	tabBar   *tview.TextView
	statusBar *tview.TextView
	inputBar *InputBar
	modal    *tview.Modal

	tabs      []*tab
	activeTab int

	// All pane primitives by their layout-node ID.
	panes map[string]*PanePrimitive

	commander Commander
	keymap    *keymap.Keymap

	workspacePath string
	onSave        func() error
}

// NewWorkspaceUI constructs the full TUI layout.
func NewWorkspaceUI(commander Commander, km *keymap.Keymap) *WorkspaceUI {
	w := &WorkspaceUI{
		panes:   make(map[string]*PanePrimitive),
		keymap:  km,
		commander: commander,
	}

	// ── Tab bar ───────────────────────────────────────────────────────────────
	w.tabBar = tview.NewTextView().
		SetDynamicColors(true).
		SetTextAlign(tview.AlignLeft)
	w.tabBar.SetBackgroundColor(tcell.ColorDefault)

	// ── Status bar ────────────────────────────────────────────────────────────
	w.statusBar = tview.NewTextView().
		SetDynamicColors(true).
		SetText(statusLine())
	w.statusBar.SetBackgroundColor(tcell.ColorDefault)

	// ── Input bar ────────────────────────────────────────────────────────────
	w.inputBar = NewInputBar(func(text string) {
		w.commander.Handle(text)
	})

	// ── Pages (one per tab) ───────────────────────────────────────────────────
	w.pages = tview.NewPages()

	// ── Root flex ────────────────────────────────────────────────────────────
	w.root = tview.NewFlex().
		SetDirection(tview.FlexRow).
		AddItem(w.tabBar, 1, 0, false).
		AddItem(w.pages, 0, 1, true).
		AddItem(w.statusBar, 1, 0, false).
		AddItem(w.inputBar.Flex, 1, 0, false)

	// ── tview Application ─────────────────────────────────────────────────────
	w.app = tview.NewApplication().
		SetRoot(w.root, true).
		EnableMouse(false)

	// Global key handler for workspace-level shortcuts.
	w.app.SetInputCapture(w.globalKeyHandler)

	// Seed first tab.
	w.addTab("main")

	return w
}

// Run starts the tview event loop (blocking).
func (w *WorkspaceUI) Run() error {
	return w.app.Run()
}

// Stop halts the tview event loop.
func (w *WorkspaceUI) Stop() {
	w.app.Stop()
}

// QueueDraw schedules a redraw from any goroutine.
func (w *WorkspaceUI) QueueDraw() {
	w.app.QueueUpdateDraw(func() {})
}

// ----------------------------------------------------------------------------
// commands.Workspace interface implementation
// ----------------------------------------------------------------------------

// ActivePaneID returns the ID of the currently focused pane.
func (w *WorkspaceUI) ActivePaneID() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.activeTab >= len(w.tabs) {
		return ""
	}
	t := w.tabs[w.activeTab]
	if t.focus == nil {
		return ""
	}
	return t.focus.id
}

// SendToActive forwards raw bytes to the active pane's PTY.
func (w *WorkspaceUI) SendToActive(data []byte) {
	w.mu.Lock()
	pp := w.activePanePrimitive()
	w.mu.Unlock()
	if pp != nil && pp.GetSession() != nil {
		pp.GetSession().Send(data)
	}
}

// StartPane launches a tool in the current active pane (replacing any empty
// placeholder with a live session).
func (w *WorkspaceUI) StartPane(alias string, entry model.RegistryEntry) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	t := w.currentTab()
	if t == nil {
		return fmt.Errorf("no active tab")
	}

	session, err := w.spawnSession(alias, entry)
	if err != nil {
		return err
	}

	// Replace or create the root node with this pane.
	pp := w.newPanePrimitive(session)
	node := &layoutNode{id: uuid.New().String(), pane: pp}
	w.panes[node.id] = pp
	t.root = node
	t.focus = node

	w.rebuildTabPage(t)
	w.focusPanePrimitive(pp)
	return nil
}

// AddPane splits the active pane in the given direction and launches a tool.
func (w *WorkspaceUI) AddPane(dir model.SplitDir, alias string, entry model.RegistryEntry) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	t := w.currentTab()
	if t == nil {
		return fmt.Errorf("no active tab")
	}

	session, err := w.spawnSession(alias, entry)
	if err != nil {
		return err
	}

	pp := w.newPanePrimitive(session)
	newNode := &layoutNode{id: uuid.New().String(), pane: pp}
	w.panes[newNode.id] = pp

	// Determine flex direction from split direction.
	var flexDir int
	var newFirst, newSecond *layoutNode

	switch dir {
	case model.SplitLeft:
		flexDir = tview.FlexColumn
		newFirst = newNode
		newSecond = t.root
	case model.SplitRight:
		flexDir = tview.FlexColumn
		newFirst = t.root
		newSecond = newNode
	case model.SplitUp:
		flexDir = tview.FlexRow
		newFirst = newNode
		newSecond = t.root
	case model.SplitDown:
		flexDir = tview.FlexRow
		newFirst = t.root
		newSecond = newNode
	}

	flex := tview.NewFlex().SetDirection(flexDir).
		AddItem(w.primitiveForNode(newFirst), 0, 1, flexDir == tview.FlexColumn || dir == model.SplitUp).
		AddItem(w.primitiveForNode(newSecond), 0, 1, false)

	sp := &splitNode{dir: flexDir, flex: flex, first: newFirst, second: newSecond}
	combinedNode := &layoutNode{id: uuid.New().String(), split: sp}
	newFirst.parent = sp
	newSecond.parent = sp

	t.root = combinedNode
	t.focus = newNode

	w.rebuildTabPage(t)
	w.focusPanePrimitive(pp)
	return nil
}

// NewTab creates a new empty tab.
func (w *WorkspaceUI) NewTab() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	name := fmt.Sprintf("tab%d", len(w.tabs)+1)
	w.addTab(name)
	w.switchToTab(len(w.tabs) - 1)
	return nil
}

// CloseActivePane removes the focused pane and its session.
func (w *WorkspaceUI) CloseActivePane() error {
	w.mu.Lock()
	defer w.mu.Unlock()

	t := w.currentTab()
	if t == nil || t.focus == nil {
		return nil
	}

	pp := t.focus.pane
	if pp != nil && pp.GetSession() != nil {
		pp.GetSession().Close()
	}
	delete(w.panes, t.focus.id)

	// If the root is the focused leaf, replace with empty placeholder.
	if t.root == t.focus {
		empty := newTab(t.name)
		t.root = empty.root
		t.focus = nil
		w.rebuildTabPage(t)
		return nil
	}

	// Detach node from its parent split — promote the sibling.
	parent := t.focus.parent
	if parent != nil {
		var sibling *layoutNode
		if parent.first == t.focus {
			sibling = parent.second
		} else {
			sibling = parent.first
		}
		// Walk upwards and find the grandparent's pointer to parent node and
		// replace it with the sibling. For simplicity, rebuild from root.
		_ = sibling
	}

	// Simplest approach: reset tab to empty if we can't find the right node.
	t.root = newTab(t.name).root
	t.focus = nil
	w.rebuildTabPage(t)
	return nil
}

// CloseActiveTab removes the active tab (and all its panes).
func (w *WorkspaceUI) CloseActiveTab() error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if len(w.tabs) <= 1 {
		return fmt.Errorf("cannot close the last tab")
	}

	t := w.tabs[w.activeTab]
	w.closeAllSessionsInNode(t.root)
	w.pages.RemovePage(t.id)

	// Remove from slice.
	w.tabs = append(w.tabs[:w.activeTab], w.tabs[w.activeTab+1:]...)
	if w.activeTab >= len(w.tabs) {
		w.activeTab = len(w.tabs) - 1
	}
	w.switchToTab(w.activeTab)
	return nil
}

// ShowMessage displays a brief notification in the status bar.
func (w *WorkspaceUI) ShowMessage(text string) {
	w.app.QueueUpdateDraw(func() {
		w.statusBar.SetText("[yellow]" + text + "[-]")
	})
}

// ShowTransientOutput opens a modal with scrollable output.
func (w *WorkspaceUI) ShowTransientOutput(title, content string) {
	w.app.QueueUpdateDraw(func() {
		tv := tview.NewTextView().
			SetDynamicColors(true).
			SetText(content).
			SetScrollable(true).
			SetWordWrap(true)
		tv.SetBorder(true).SetTitle(" " + title + " ")
		tv.SetBorderColor(tcell.ColorYellow)

		tv.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
			if event.Key() == tcell.KeyEscape || event.Key() == tcell.KeyEnter ||
				event.Key() == tcell.KeyCtrlC {
				w.pages.RemovePage("transient")
				w.app.SetFocus(w.inputBar.Field())
			}
			return event
		})

		w.pages.AddPage("transient", tv, true, true)
		w.app.SetFocus(tv)
	})
}

// ListActivePanes is the public listing method used by the adapter in app.go.
// (Defined below; this note exists to mark the canonical location.)

// FocusPane focuses the pane with the given node ID.
func (w *WorkspaceUI) FocusPane(id string) error {
	w.mu.Lock()
	pp, ok := w.panes[id]
	w.mu.Unlock()
	if !ok {
		// Try prefix match.
		w.mu.Lock()
		for nodeID, p := range w.panes {
			if strings.HasPrefix(nodeID, id) {
				pp = p
				break
			}
		}
		w.mu.Unlock()
	}
	if pp == nil {
		return fmt.Errorf("pane %q not found", id)
	}
	w.app.QueueUpdateDraw(func() {
		w.focusPanePrimitive(pp)
	})
	return nil
}

// SwapPanes is a stub (full implementation requires rebuilding the layout tree).
func (w *WorkspaceUI) SwapPanes(a, b string) error {
	return fmt.Errorf("swap not yet implemented")
}

// SetTitle sets a pane's title.
func (w *WorkspaceUI) SetTitle(paneID, title string) {
	w.app.QueueUpdateDraw(func() {
		w.mu.Lock()
		pp := w.panes[paneID]
		w.mu.Unlock()
		if pp != nil {
			pp.Box.SetTitle(" " + title + " ")
		}
	})
}

// ----------------------------------------------------------------------------
// commands.Workspace: ListPanes concrete implementation
// ----------------------------------------------------------------------------

// ListActivePanes returns summary info for all live panes.
// (Mirrors commands.PaneInfo without importing the commands package.)
func (w *WorkspaceUI) ListActivePanes() []activePaneInfo {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []activePaneInfo
	for id, pp := range w.panes {
		sess := pp.GetSession()
		if sess == nil {
			continue
		}
		meta := sess.Meta()
		out = append(out, activePaneInfo{
			ID:       id,
			ToolName: meta.ToolName,
			State:    meta.State,
		})
	}
	return out
}

type activePaneInfo struct {
	ID       string
	ToolName string
	State    model.SessionState
}

// ----------------------------------------------------------------------------
// Internal helpers
// ----------------------------------------------------------------------------

func (w *WorkspaceUI) addTab(name string) {
	t := newTab(name)
	w.tabs = append(w.tabs, t)

	// Build placeholder page.
	placeholder := tview.NewBox().
		SetBorder(true).
		SetTitle(" empty — /start <alias> to launch a tool ").
		SetBorderColor(tcell.ColorGray)
	w.pages.AddPage(t.id, placeholder, true, len(w.tabs) == 1)
	w.renderTabBar()
}

func (w *WorkspaceUI) switchToTab(idx int) {
	if idx < 0 || idx >= len(w.tabs) {
		return
	}
	w.activeTab = idx
	t := w.tabs[idx]
	w.pages.SwitchToPage(t.id)
	w.renderTabBar()
	// Restore focus to the active pane if possible.
	if t.focus != nil && t.focus.pane != nil {
		w.focusPanePrimitive(t.focus.pane)
	}
}

func (w *WorkspaceUI) renderTabBar() {
	var sb strings.Builder
	for i, t := range w.tabs {
		if i == w.activeTab {
			fmt.Fprintf(&sb, " [black:green] %s [-:-] ", t.name)
		} else {
			fmt.Fprintf(&sb, " [gray] %s [-] ", t.name)
		}
	}
	sb.WriteString("  [darkgray]Alt+[ / Alt+] to switch[-]")
	w.tabBar.SetText(sb.String())
}

func (w *WorkspaceUI) currentTab() *tab {
	if w.activeTab < 0 || w.activeTab >= len(w.tabs) {
		return nil
	}
	return w.tabs[w.activeTab]
}

func (w *WorkspaceUI) rebuildTabPage(t *tab) {
	prim := w.primitiveForNode(t.root)
	w.pages.AddAndSwitchToPage(t.id, prim, true)
	w.renderTabBar()
}

// primitiveForNode recursively converts a layout tree into a tview.Primitive.
func (w *WorkspaceUI) primitiveForNode(node *layoutNode) tview.Primitive {
	if node == nil {
		return tview.NewBox()
	}
	if node.pane != nil {
		node.pane.SetBorder(true)
		return node.pane
	}
	if node.split != nil {
		return node.split.flex
	}
	return tview.NewBox()
}

func (w *WorkspaceUI) activePanePrimitive() *PanePrimitive {
	t := w.currentTab()
	if t == nil || t.focus == nil {
		return nil
	}
	return t.focus.pane
}

func (w *WorkspaceUI) focusPanePrimitive(pp *PanePrimitive) {
	w.app.SetFocus(pp)
}

// spawnSession creates and starts a PTY session for the given alias/entry.
// Must be called with w.mu held.
func (w *WorkspaceUI) spawnSession(alias string, entry model.RegistryEntry) (*internalPty.Session, error) {
	// Default terminal size; will be corrected by the first SetRect call.
	cols, rows := 80, 24
	session, err := internalPty.NewSession(
		alias,          // alias
		entry.Command,  // toolName
		entry.Command,  // command (executable)
		entry.Args,
		entry.Env,
		entry.CWD,
		cols, rows,
	)
	if err != nil {
		return nil, fmt.Errorf("create session for %s: %w", alias, err)
	}

	session.OnOutput = func(id string) {
		w.app.QueueUpdateDraw(func() {})
	}
	session.OnExit = func(id string, code int) {
		log.Info().Str("session", id).Int("code", code).Msg("session exited")
		w.app.QueueUpdateDraw(func() {
			w.ShowMessage(fmt.Sprintf("[yellow]session %s exited (code %d)[-]", id[:8], code))
		})
	}

	if err := session.Start(); err != nil {
		return nil, err
	}
	return session, nil
}

func (w *WorkspaceUI) newPanePrimitive(session *internalPty.Session) *PanePrimitive {
	pp := NewPanePrimitive(session)
	pp.SetBorder(true)
	pp.SetBorderColor(tcell.ColorGray)
	return pp
}

func (w *WorkspaceUI) closeAllSessionsInNode(node *layoutNode) {
	if node == nil {
		return
	}
	if node.pane != nil && node.pane.GetSession() != nil {
		node.pane.GetSession().Close()
		delete(w.panes, node.id)
		return
	}
	if node.split != nil {
		w.closeAllSessionsInNode(node.split.first)
		w.closeAllSessionsInNode(node.split.second)
	}
}

// ----------------------------------------------------------------------------
// Global key handler (Alt-arrows, Alt-[/], Ctrl-Q, etc.)
// ----------------------------------------------------------------------------

func (w *WorkspaceUI) globalKeyHandler(event *tcell.EventKey) *tcell.EventKey {
	action := w.keymap.Action(event)
	switch action {
	case keymap.ActionQuit:
		w.app.Stop()
		return nil

	case keymap.ActionPrevTab:
		w.mu.Lock()
		idx := w.activeTab - 1
		if idx < 0 {
			idx = len(w.tabs) - 1
		}
		w.mu.Unlock()
		w.app.QueueUpdateDraw(func() { w.switchToTab(idx) })
		return nil

	case keymap.ActionNextTab:
		w.mu.Lock()
		idx := (w.activeTab + 1) % len(w.tabs)
		w.mu.Unlock()
		w.app.QueueUpdateDraw(func() { w.switchToTab(idx) })
		return nil

	case keymap.ActionFocusInput:
		w.app.SetFocus(w.inputBar.Field())
		return nil

	case keymap.ActionNewTab:
		_ = w.NewTab()
		return nil

	case keymap.ActionSaveWS:
		if w.onSave != nil {
			if err := w.onSave(); err != nil {
				w.ShowMessage("[red]save failed: " + err.Error())
			} else {
				w.ShowMessage("[green]workspace saved")
			}
		}
		return nil
	}

	// Alt+arrow pane focus navigation (simple: focus input bar as fallback).
	mod := event.Modifiers()
	if mod&tcell.ModAlt != 0 {
		switch event.Key() {
		case tcell.KeyLeft, tcell.KeyRight, tcell.KeyUp, tcell.KeyDown:
			// TODO: implement spatial pane focus traversal.
			return nil
		}
	}

	return event
}

// SetOnSave registers a callback for Ctrl+S (workspace save).
func (w *WorkspaceUI) SetOnSave(fn func() error) {
	w.onSave = fn
}

// App returns the underlying tview.Application.
func (w *WorkspaceUI) App() *tview.Application {
	return w.app
}

// ----------------------------------------------------------------------------
// Status line helper
// ----------------------------------------------------------------------------

func statusLine() string {
	return "[gray]Ctrl+Q quit  ·  Alt+[/] tabs  ·  Alt+↑↓←→ panes  ·  / cmds  ·  ! shell[-]"
}
