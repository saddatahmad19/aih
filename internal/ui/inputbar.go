package ui

import (
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// InputBar wraps a tview.InputField and adds:
//   - Visual mode indicator  (/ = command, ! = shell, » = passthrough)
//   - Submit callback
//   - Ctrl+C to clear field without sending
type InputBar struct {
	*tview.Flex
	field    *tview.InputField
	modeView *tview.TextView
	onSubmit func(text string)
}

// NewInputBar constructs the bottom input bar.
// onSubmit is called with the raw text (including / or ! prefix) each time
// the user presses Enter.
func NewInputBar(onSubmit func(text string)) *InputBar {
	modeView := tview.NewTextView().
		SetDynamicColors(true).
		SetText("[gray]»[-]")
	modeView.SetBackgroundColor(tcell.ColorDefault)

	field := tview.NewInputField().
		SetLabel("").
		SetFieldBackgroundColor(tcell.ColorDefault).
		SetFieldTextColor(tcell.ColorDefault).
		SetPlaceholder("  type / for commands, ! for shell, or just type to send…").
		SetPlaceholderTextColor(tcell.ColorDarkGray)

	bar := &InputBar{
		Flex:     tview.NewFlex(),
		field:    field,
		modeView: modeView,
		onSubmit: onSubmit,
	}

	bar.Flex.
		SetDirection(tview.FlexColumn).
		AddItem(modeView, 3, 0, false).
		AddItem(field, 0, 1, true)

	bar.Flex.SetBackgroundColor(tcell.ColorDefault)

	// Update mode indicator on every keystroke.
	field.SetChangedFunc(func(text string) {
		bar.updateModeView(text)
	})

	// Submit on Enter.
	field.SetDoneFunc(func(key tcell.Key) {
		if key != tcell.KeyEnter {
			return
		}
		text := strings.TrimRight(field.GetText(), "\n\r")
		if text != "" && onSubmit != nil {
			onSubmit(text)
		}
		field.SetText("")
		bar.updateModeView("")
	})

	// Override InputHandler to intercept Ctrl+C (clear) without propagating.
	field.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyCtrlC {
			field.SetText("")
			bar.updateModeView("")
			return nil // consumed
		}
		return event
	})

	return bar
}

// updateModeView refreshes the mode indicator based on the current input.
func (b *InputBar) updateModeView(text string) {
	switch {
	case strings.HasPrefix(text, "/"):
		b.modeView.SetText("[cyan]CMD[-]")
	case strings.HasPrefix(text, "!"):
		b.modeView.SetText("[yellow]SH[-] ")
	default:
		b.modeView.SetText("[gray] »[-] ")
	}
}

// SetOnSubmit replaces the submit callback.
func (b *InputBar) SetOnSubmit(fn func(text string)) {
	b.onSubmit = fn
}

// Field returns the underlying tview.InputField (for focus management).
func (b *InputBar) Field() *tview.InputField {
	return b.field
}

// SetText programmatically sets the input content (e.g., for pre-filling).
func (b *InputBar) SetText(text string) {
	b.field.SetText(text)
	b.updateModeView(text)
}

// Clear empties the input field.
func (b *InputBar) Clear() {
	b.field.SetText("")
	b.updateModeView("")
}
