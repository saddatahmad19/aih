// Package keymap defines configurable keyboard shortcuts.
package keymap

import "github.com/gdamore/tcell/v2"

// Action names — these are the semantic actions the keymap maps keys to.
const (
	ActionFocusLeft   = "focus_left"
	ActionFocusRight  = "focus_right"
	ActionFocusUp     = "focus_up"
	ActionFocusDown   = "focus_down"
	ActionPrevTab     = "prev_tab"
	ActionNextTab     = "next_tab"
	ActionSaveWS      = "save_workspace"
	ActionQuit        = "quit"
	ActionReloadCfg   = "reload_config"
	ActionScrollUp    = "scroll_up"
	ActionScrollDown  = "scroll_down"
	ActionFocusInput  = "focus_input"
	ActionClosePane   = "close_pane"
	ActionNewTab      = "new_tab"
)

// Binding maps a single key chord to a semantic action.
type Binding struct {
	Key  tcell.Key
	Mod  tcell.ModMask
	Rune rune   // only used when Key == tcell.KeyRune
}

// Keymap is the central key-to-action registry.
type Keymap struct {
	bindings map[string][]Binding
}

// Default returns the built-in keymap.
func Default() *Keymap {
	km := &Keymap{bindings: make(map[string][]Binding)}

	// Pane navigation — Alt + arrow
	km.Add(ActionFocusLeft, Binding{Key: tcell.KeyLeft, Mod: tcell.ModAlt})
	km.Add(ActionFocusRight, Binding{Key: tcell.KeyRight, Mod: tcell.ModAlt})
	km.Add(ActionFocusUp, Binding{Key: tcell.KeyUp, Mod: tcell.ModAlt})
	km.Add(ActionFocusDown, Binding{Key: tcell.KeyDown, Mod: tcell.ModAlt})

	// Tab navigation — Alt + [ / ]
	km.Add(ActionPrevTab, Binding{Key: tcell.KeyRune, Mod: tcell.ModAlt, Rune: '['})
	km.Add(ActionNextTab, Binding{Key: tcell.KeyRune, Mod: tcell.ModAlt, Rune: ']'})

	// Workspace
	km.Add(ActionSaveWS, Binding{Key: tcell.KeyCtrlS})
	km.Add(ActionQuit, Binding{Key: tcell.KeyCtrlQ})
	km.Add(ActionReloadCfg, Binding{Key: tcell.KeyCtrlR})

	// Scrollback
	km.Add(ActionScrollUp, Binding{Key: tcell.KeyPgUp})
	km.Add(ActionScrollDown, Binding{Key: tcell.KeyPgDn})

	// Misc
	km.Add(ActionFocusInput, Binding{Key: tcell.KeyCtrlSpace})
	km.Add(ActionNewTab, Binding{Key: tcell.KeyCtrlT})

	return km
}

// Add registers a binding for the given action.
func (km *Keymap) Add(action string, b Binding) {
	km.bindings[action] = append(km.bindings[action], b)
}

// Action returns the action name matching the given event, or "" if none.
func (km *Keymap) Action(event *tcell.EventKey) string {
	for action, bindings := range km.bindings {
		for _, b := range bindings {
			if b.Key != event.Key() {
				continue
			}
			if b.Mod != 0 && event.Modifiers()&b.Mod == 0 {
				continue
			}
			if b.Key == tcell.KeyRune && b.Rune != event.Rune() {
				continue
			}
			return action
		}
	}
	return ""
}

// Bindings returns all bindings for a given action.
func (km *Keymap) Bindings(action string) []Binding {
	return km.bindings[action]
}

// AllActions returns every registered action name.
func (km *Keymap) AllActions() []string {
	out := make([]string, 0, len(km.bindings))
	for a := range km.bindings {
		out = append(out, a)
	}
	return out
}
