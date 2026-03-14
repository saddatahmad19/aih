package pty

import (
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/hinshun/vt10x"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewEmulator_DefaultsClampNegative(t *testing.T) {
	e := NewEmulator(0, 0)
	cols, rows := e.Size()
	assert.Equal(t, 80, cols)
	assert.Equal(t, 24, rows)
}

func TestNewEmulator_CustomSize(t *testing.T) {
	e := NewEmulator(120, 40)
	cols, rows := e.Size()
	assert.Equal(t, 120, cols)
	assert.Equal(t, 40, rows)
}

func TestEmulator_Resize(t *testing.T) {
	e := NewEmulator(80, 24)
	e.Resize(132, 50)
	cols, rows := e.Size()
	assert.Equal(t, 132, cols)
	assert.Equal(t, 50, rows)
}

func TestEmulator_Resize_IgnoresNonPositive(t *testing.T) {
	e := NewEmulator(80, 24)
	e.Resize(0, 0)
	cols, rows := e.Size()
	// Should not have changed.
	assert.Equal(t, 80, cols)
	assert.Equal(t, 24, rows)
}

func TestEmulator_Write_PlainText(t *testing.T) {
	e := NewEmulator(80, 24)
	e.Write([]byte("hello"))
	// Verify the characters appear in the first row.
	assert.Equal(t, 'h', e.CellAt(0, 0).Char)
	assert.Equal(t, 'e', e.CellAt(0, 1).Char)
	assert.Equal(t, 'l', e.CellAt(0, 2).Char)
	assert.Equal(t, 'l', e.CellAt(0, 3).Char)
	assert.Equal(t, 'o', e.CellAt(0, 4).Char)
}

func TestEmulator_Write_ClearsOnFormFeed(t *testing.T) {
	e := NewEmulator(80, 24)
	e.Write([]byte("hello\r\n"))
	e.Write([]byte("\x1b[2J")) // ED2 — erase entire screen
	// After clearing, first cell should be blank.
	cell := e.CellAt(0, 0)
	assert.True(t, cell.Char == ' ' || cell.Char == 0)
}

func TestEmulator_CellAt_OutOfBounds_ReturnsBlank(t *testing.T) {
	e := NewEmulator(10, 5)
	cell := e.CellAt(-1, -1)
	assert.Equal(t, ' ', cell.Char)
	assert.Equal(t, tcell.ColorDefault, cell.FG)
	assert.Equal(t, tcell.ColorDefault, cell.BG)

	cell = e.CellAt(100, 100)
	assert.Equal(t, ' ', cell.Char)
}

func TestEmulator_Cursor_InitialPosition(t *testing.T) {
	e := NewEmulator(80, 24)
	row, col, _ := e.Cursor()
	assert.Equal(t, 0, row)
	assert.Equal(t, 0, col)
}

func TestEmulator_Cursor_AfterWrite(t *testing.T) {
	e := NewEmulator(80, 24)
	e.Write([]byte("hi"))
	_, col, _ := e.Cursor()
	assert.Equal(t, 2, col)
}

func TestEmulator_Snapshot_Dimensions(t *testing.T) {
	e := NewEmulator(40, 10)
	grid := e.Snapshot()
	require.Len(t, grid, 10, "expected 10 rows")
	for r, row := range grid {
		assert.Len(t, row, 40, "expected 40 cols in row %d", r)
	}
}

func TestEmulator_Write_CarriageReturnNewline(t *testing.T) {
	e := NewEmulator(80, 24)
	e.Write([]byte("line1\r\nline2"))
	// "line1" on row 0, "line2" on row 1.
	assert.Equal(t, 'l', e.CellAt(0, 0).Char)
	assert.Equal(t, 'l', e.CellAt(1, 0).Char)
}

func TestEmulator_Write_Concurrent(t *testing.T) {
	// Verify the mutex does not deadlock under concurrent writes.
	e := NewEmulator(80, 24)
	done := make(chan struct{}, 4)
	for i := 0; i < 4; i++ {
		go func() {
			for j := 0; j < 100; j++ {
				e.Write([]byte("ping"))
			}
			done <- struct{}{}
		}()
	}
	for i := 0; i < 4; i++ {
		<-done
	}
}

// ─── vtColorToTcell ──────────────────────────────────────────────────────────

func TestVtColorToTcell_Default(t *testing.T) {
	// vt10x.DefaultFG / DefaultBG → tcell.ColorDefault
	assert.Equal(t, tcell.ColorDefault, vtColorToTcell(vt10x.DefaultFG))
	assert.Equal(t, tcell.ColorDefault, vtColorToTcell(vt10x.DefaultBG))
}
