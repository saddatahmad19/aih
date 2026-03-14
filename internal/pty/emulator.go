// Package pty provides PTY session management and terminal emulation.
package pty

import (
	"sync"

	"github.com/gdamore/tcell/v2"
	"github.com/hinshun/vt10x"
)

// ----------------------------------------------------------------------------
// EmulatorCell — our own cell type, decoupled from vt10x internals
// ----------------------------------------------------------------------------

// EmulatorCell is a single cell in the virtual screen buffer.
type EmulatorCell struct {
	Char      rune
	FG        tcell.Color
	BG        tcell.Color
	Bold      bool
	Underline bool
	Blink     bool
	Reverse   bool
	Dim       bool
}

// ----------------------------------------------------------------------------
// Emulator
// ----------------------------------------------------------------------------

// Emulator wraps a vt10x terminal state machine in a thread-safe shell.
// It accepts raw PTY bytes via Write and exposes a read-only snapshot of the
// virtual screen that the UI can render.
type Emulator struct {
	mu   sync.RWMutex
	vt   vt10x.Terminal
	cols int
	rows int
}

// NewEmulator allocates an Emulator sized to (cols × rows).
func NewEmulator(cols, rows int) *Emulator {
	if cols <= 0 {
		cols = 80
	}
	if rows <= 0 {
		rows = 24
	}
	return &Emulator{
		vt:   vt10x.New(vt10x.WithSize(cols, rows)),
		cols: cols,
		rows: rows,
	}
}

// Write feeds raw bytes from the PTY into the terminal state machine.
// Thread-safe: can be called concurrently from the PTY reader goroutine.
func (e *Emulator) Write(data []byte) {
	if len(data) == 0 {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	_, _ = e.vt.Write(data)
}

// Resize changes the virtual terminal dimensions and informs vt10x.
// The caller is responsible for also calling pty.Setsize on the OS fd.
func (e *Emulator) Resize(cols, rows int) {
	if cols <= 0 || rows <= 0 {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.cols = cols
	e.rows = rows
	e.vt.Resize(cols, rows)
}

// Size returns the current (cols, rows) dimensions.
func (e *Emulator) Size() (cols, rows int) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.cols, e.rows
}

// CellAt returns the EmulatorCell at the given screen position.
// Row and col are zero-based. Out-of-bounds returns a blank cell.
func (e *Emulator) CellAt(row, col int) EmulatorCell {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if row < 0 || row >= e.rows || col < 0 || col >= e.cols {
		return EmulatorCell{Char: ' ', FG: tcell.ColorDefault, BG: tcell.ColorDefault}
	}
	e.vt.Lock()
	raw := e.vt.Cell(col, row) // vt10x View.Cell(x, y) is (col, row)
	e.vt.Unlock()
	return convertCell(raw)
}

// Cursor returns the current cursor position and whether it is hidden.
func (e *Emulator) Cursor() (row, col int, hidden bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	e.vt.Lock()
	c := e.vt.Cursor()
	hidden = !e.vt.CursorVisible()
	e.vt.Unlock()
	return c.Y, c.X, hidden
}

// Title returns the window title string set by the running application
// (via OSC 0 or OSC 2 sequences).
func (e *Emulator) Title() string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	e.vt.Lock()
	title := e.vt.Title()
	e.vt.Unlock()
	return title
}

// Snapshot renders the full visible screen as a 2-D slice of EmulatorCells.
// Useful for scrollback capture or tests. rows × cols ordering.
func (e *Emulator) Snapshot() [][]EmulatorCell {
	e.mu.RLock()
	defer e.mu.RUnlock()
	e.vt.Lock()
	defer e.vt.Unlock()
	grid := make([][]EmulatorCell, e.rows)
	for r := 0; r < e.rows; r++ {
		grid[r] = make([]EmulatorCell, e.cols)
		for c := 0; c < e.cols; c++ {
			grid[r][c] = convertCell(e.vt.Cell(c, r)) // vt10x Cell(x, y) = (col, row)
		}
	}
	return grid
}

// ----------------------------------------------------------------------------
// Color / attribute conversion helpers
// ----------------------------------------------------------------------------

// convertCell maps a raw vt10x.Glyph to our EmulatorCell.
func convertCell(raw vt10x.Glyph) EmulatorCell {
	ch := raw.Char
	if ch == 0 {
		ch = ' '
	}
	return EmulatorCell{
		Char: ch,
		FG:   vtColorToTcell(raw.FG),
		BG:   vtColorToTcell(raw.BG),
	}
}

// vtColorToTcell converts a vt10x Color value to a tcell.Color.
//
// vt10x Color encoding:
//   - vt10x.DefaultFG / DefaultBG → tcell.ColorDefault
//   - 0–255 (ANSI/xterm)          → palette index
//   - Values with bit 24 set encode 24-bit RGB: (r<<16 | g<<8 | b) | (1<<24)
//
// NOTE: If the palette mapping looks off, adjust the index arithmetic here.
func vtColorToTcell(c vt10x.Color) tcell.Color {
	if c == vt10x.DefaultFG || c == vt10x.DefaultBG {
		return tcell.ColorDefault
	}
	v := int32(c)
	// 24-bit RGB colour: vt10x sets bit 1<<24 as a flag.
	if v&(1<<24) != 0 {
		rgb := v &^ (1 << 24)
		r := int32((rgb >> 16) & 0xFF)
		g := int32((rgb >> 8) & 0xFF)
		b := int32(rgb & 0xFF)
		return tcell.NewRGBColor(r, g, b)
	}
	// Indexed colour: vt10x ANSI [0, 16) and xterm [16, 256).
	if v < 256 {
		return tcell.PaletteColor(int(v))
	}
	return tcell.ColorDefault
}
