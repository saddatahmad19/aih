package ui

import (
	"fmt"
	"sync"

	"github.com/aih-project/aih/internal/pty"
	"github.com/aih-project/aih/pkg/model"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// PanePrimitive is a tview.Primitive that renders the screen buffer of a
// PTY-backed session. It reads cell data from the session's Emulator and
// paints them directly onto the tcell.Screen during Draw().
//
// Key design constraints:
//   - Draw() is called on the tview event loop goroutine.
//   - The Emulator is read-locked; writes happen only on the reader goroutine.
//   - PTY input (key events) is serialised through session.Send().
type PanePrimitive struct {
	*tview.Box

	mu           sync.RWMutex
	session      *pty.Session
	scrollOffset int // lines scrolled back (0 = live view)
	hasFocus     bool

	// Decoration
	title    string
	showBorder bool
}

// NewPanePrimitive creates a PanePrimitive for the given session.
func NewPanePrimitive(session *pty.Session) *PanePrimitive {
	p := &PanePrimitive{
		Box:        tview.NewBox(),
		session:    session,
		showBorder: true,
	}
	p.updateTitle()
	return p
}

func (p *PanePrimitive) updateTitle() {
	if p.session == nil {
		p.title = "empty"
		return
	}
	meta := p.session.Meta()
	state := ""
	switch meta.State {
	case model.StateStopped:
		state = " [stopped]"
	case model.StateCrashed:
		state = " [crashed]"
	}
	p.title = fmt.Sprintf(" %s%s [%s] ", meta.ToolName, state, meta.ID[:8])
	p.Box.SetTitle(p.title)
}

// ----------------------------------------------------------------------------
// tview.Primitive interface
// ----------------------------------------------------------------------------

// Draw renders the emulator screen buffer to the tcell screen.
func (p *PanePrimitive) Draw(screen tcell.Screen) {
	// Draw border + background via the embedded Box.
	p.Box.DrawForSubclass(screen, p)

	x, y, width, height := p.GetInnerRect()
	if width <= 0 || height <= 0 || p.session == nil {
		return
	}

	emu := p.session.Emulator()
	emu_cols, emu_rows := emu.Size()

	p.updateTitle()
	p.Box.SetTitle(p.title)

	// Render cell by cell.
	for row := 0; row < height && row < emu_rows; row++ {
		for col := 0; col < width && col < emu_cols; col++ {
			cell := emu.CellAt(row+p.scrollOffset, col)
			ch := cell.Char
			if ch == 0 {
				ch = ' '
			}

			style := tcell.StyleDefault.
				Foreground(cell.FG).
				Background(cell.BG)
			if cell.Bold {
				style = style.Bold(true)
			}
			if cell.Underline {
				style = style.Underline(true)
			}
			if cell.Blink {
				style = style.Blink(true)
			}
			if cell.Reverse {
				style = style.Reverse(true)
			}

			screen.SetContent(x+col, y+row, ch, nil, style)
		}
	}

	// Draw cursor when we own focus and are in live view.
	if p.hasFocus && p.scrollOffset == 0 {
		curRow, curCol, hidden := emu.Cursor()
		if !hidden && curRow >= 0 && curRow < height && curCol >= 0 && curCol < width {
			cell := emu.CellAt(curRow, curCol)
			ch := cell.Char
			if ch == 0 {
				ch = ' '
			}
			style := tcell.StyleDefault.Reverse(true)
			screen.SetContent(x+curCol, y+curRow, ch, nil, style)
			screen.ShowCursor(x+curCol, y+curRow)
		}
	}
}

// SetRect overrides tview.Box.SetRect to propagate resize events to the PTY.
func (p *PanePrimitive) SetRect(x, y, width, height int) {
	p.Box.SetRect(x, y, width, height)
	// Compute inner area (subtract borders).
	_, _, w, h := p.GetInnerRect()
	if w > 0 && h > 0 && p.session != nil {
		if err := p.session.Resize(w, h); err != nil {
			// Non-fatal: the PTY might not be started yet.
			_ = err
		}
	}
}

// InputHandler intercepts key events when the pane is focused.
// All keys are converted to the appropriate byte sequences and sent to the PTY.
// Navigation keys (Alt+arrows, Alt+[/]) bubble up for the workspace to handle.
func (p *PanePrimitive) InputHandler() func(event *tcell.EventKey, setFocus func(p tview.Primitive)) {
	return p.WrapInputHandler(func(event *tcell.EventKey, setFocus func(tview.Primitive)) {
		// Scrollback shortcuts — handled locally.
		switch event.Key() {
		case tcell.KeyPgUp:
			p.scrollUp(10)
			return
		case tcell.KeyPgDn:
			p.scrollDown(10)
			return
		}

		// Let workspace-level navigation keys bubble (Alt+arrows / Alt+[/]).
		if event.Modifiers()&tcell.ModAlt != 0 {
			return // don't consume; bubble to parent
		}

		// Everything else: forward bytes to the PTY.
		if data := keyEventToBytes(event); data != nil && p.session != nil {
			p.session.Send(data)
		}
	})
}

// Focus implements tview.Primitive.
func (p *PanePrimitive) Focus(delegate func(p tview.Primitive)) {
	p.mu.Lock()
	p.hasFocus = true
	p.mu.Unlock()
	p.Box.SetBorderColor(tcell.ColorGreen)
	p.Box.Focus(delegate)
}

// Blur implements tview.Primitive.
func (p *PanePrimitive) Blur() {
	p.mu.Lock()
	p.hasFocus = false
	p.mu.Unlock()
	p.Box.SetBorderColor(tcell.ColorGray)
	p.Box.Blur()
}

// HasFocus implements tview.Primitive.
func (p *PanePrimitive) HasFocus() bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.hasFocus
}

// GetSession returns the underlying session (may be nil for an empty pane).
func (p *PanePrimitive) GetSession() *pty.Session {
	return p.session
}

// SetSession replaces the session (used when reusing a pane slot).
func (p *PanePrimitive) SetSession(s *pty.Session) {
	p.mu.Lock()
	p.session = s
	p.scrollOffset = 0
	p.mu.Unlock()
	p.updateTitle()
}

// ----------------------------------------------------------------------------
// Scrollback helpers
// ----------------------------------------------------------------------------

func (p *PanePrimitive) scrollUp(lines int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.scrollOffset += lines
	_, rows := p.session.Emulator().Size()
	if p.scrollOffset > rows {
		p.scrollOffset = rows
	}
}

func (p *PanePrimitive) scrollDown(lines int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.scrollOffset -= lines
	if p.scrollOffset < 0 {
		p.scrollOffset = 0
	}
}

func (p *PanePrimitive) resetScroll() {
	p.mu.Lock()
	p.scrollOffset = 0
	p.mu.Unlock()
}

// ----------------------------------------------------------------------------
// Key-event → PTY byte sequence conversion
// ----------------------------------------------------------------------------

// keyEventToBytes converts a tcell.EventKey into the VT byte sequence that
// should be written to the PTY master.
func keyEventToBytes(ev *tcell.EventKey) []byte {
	if ev.Key() == tcell.KeyRune {
		r := ev.Rune()
		// Ctrl+letter combos arrive as KeyRune with ModCtrl and the letter.
		if ev.Modifiers()&tcell.ModCtrl != 0 && r >= 'a' && r <= 'z' {
			return []byte{byte(r - 'a' + 1)}
		}
		return []byte(string(r))
	}

	switch ev.Key() {
	case tcell.KeyEnter:
		return []byte{'\r'}
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		return []byte{'\x7f'}
	case tcell.KeyTab:
		return []byte{'\t'}
	case tcell.KeyEscape:
		return []byte{'\x1b'}
	case tcell.KeyDelete:
		return []byte{'\x1b', '[', '3', '~'}
	case tcell.KeyInsert:
		return []byte{'\x1b', '[', '2', '~'}
	case tcell.KeyHome:
		return []byte{'\x1b', '[', 'H'}
	case tcell.KeyEnd:
		return []byte{'\x1b', '[', 'F'}
	case tcell.KeyPgUp:
		return []byte{'\x1b', '[', '5', '~'}
	case tcell.KeyPgDn:
		return []byte{'\x1b', '[', '6', '~'}
	case tcell.KeyUp:
		return []byte{'\x1b', '[', 'A'}
	case tcell.KeyDown:
		return []byte{'\x1b', '[', 'B'}
	case tcell.KeyRight:
		return []byte{'\x1b', '[', 'C'}
	case tcell.KeyLeft:
		return []byte{'\x1b', '[', 'D'}
	case tcell.KeyF1:
		return []byte{'\x1b', 'O', 'P'}
	case tcell.KeyF2:
		return []byte{'\x1b', 'O', 'Q'}
	case tcell.KeyF3:
		return []byte{'\x1b', 'O', 'R'}
	case tcell.KeyF4:
		return []byte{'\x1b', 'O', 'S'}
	case tcell.KeyF5:
		return []byte{'\x1b', '[', '1', '5', '~'}
	case tcell.KeyF6:
		return []byte{'\x1b', '[', '1', '7', '~'}
	case tcell.KeyF7:
		return []byte{'\x1b', '[', '1', '8', '~'}
	case tcell.KeyF8:
		return []byte{'\x1b', '[', '1', '9', '~'}
	case tcell.KeyF9:
		return []byte{'\x1b', '[', '2', '0', '~'}
	case tcell.KeyF10:
		return []byte{'\x1b', '[', '2', '1', '~'}
	case tcell.KeyF11:
		return []byte{'\x1b', '[', '2', '3', '~'}
	case tcell.KeyF12:
		return []byte{'\x1b', '[', '2', '4', '~'}
	// Named ctrl combos
	case tcell.KeyCtrlC:
		return []byte{'\x03'}
	case tcell.KeyCtrlD:
		return []byte{'\x04'}
	case tcell.KeyCtrlZ:
		return []byte{'\x1a'}
	case tcell.KeyCtrlL:
		return []byte{'\x0c'}
	case tcell.KeyCtrlA:
		return []byte{'\x01'}
	case tcell.KeyCtrlE:
		return []byte{'\x05'}
	case tcell.KeyCtrlU:
		return []byte{'\x15'}
	case tcell.KeyCtrlK:
		return []byte{'\x0b'}
	case tcell.KeyCtrlW:
		return []byte{'\x17'}
	}
	return nil
}
