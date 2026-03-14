package keymap

import (
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDefault_HasExpectedActions(t *testing.T) {
	km := Default()
	required := []string{
		ActionFocusLeft, ActionFocusRight, ActionFocusUp, ActionFocusDown,
		ActionPrevTab, ActionNextTab,
		ActionSaveWS, ActionQuit,
		ActionScrollUp, ActionScrollDown,
	}
	for _, action := range required {
		bindings := km.Bindings(action)
		assert.NotEmpty(t, bindings, "action %q should have at least one binding", action)
	}
}

func TestAction_CtrlQ_ReturnsQuit(t *testing.T) {
	km := Default()
	event := tcell.NewEventKey(tcell.KeyCtrlQ, 0, tcell.ModNone)
	action := km.Action(event)
	assert.Equal(t, ActionQuit, action)
}

func TestAction_CtrlS_ReturnsSave(t *testing.T) {
	km := Default()
	event := tcell.NewEventKey(tcell.KeyCtrlS, 0, tcell.ModNone)
	action := km.Action(event)
	assert.Equal(t, ActionSaveWS, action)
}

func TestAction_AltLeft_ReturnsFocusLeft(t *testing.T) {
	km := Default()
	event := tcell.NewEventKey(tcell.KeyLeft, 0, tcell.ModAlt)
	action := km.Action(event)
	assert.Equal(t, ActionFocusLeft, action)
}

func TestAction_AltRight_ReturnsFocusRight(t *testing.T) {
	km := Default()
	event := tcell.NewEventKey(tcell.KeyRight, 0, tcell.ModAlt)
	action := km.Action(event)
	assert.Equal(t, ActionFocusRight, action)
}

func TestAction_AltBracketLeft_ReturnsPrevTab(t *testing.T) {
	km := Default()
	event := tcell.NewEventKey(tcell.KeyRune, '[', tcell.ModAlt)
	action := km.Action(event)
	assert.Equal(t, ActionPrevTab, action)
}

func TestAction_AltBracketRight_ReturnsNextTab(t *testing.T) {
	km := Default()
	event := tcell.NewEventKey(tcell.KeyRune, ']', tcell.ModAlt)
	action := km.Action(event)
	assert.Equal(t, ActionNextTab, action)
}

func TestAction_Unknown_ReturnsEmpty(t *testing.T) {
	km := Default()
	// F24 is unlikely to be bound.
	event := tcell.NewEventKey(tcell.KeyF24, 0, tcell.ModNone)
	action := km.Action(event)
	assert.Empty(t, action)
}

func TestAdd_CustomBinding(t *testing.T) {
	km := Default()
	const customAction = "my_custom_action"
	km.Add(customAction, Binding{Key: tcell.KeyF12})

	event := tcell.NewEventKey(tcell.KeyF12, 0, tcell.ModNone)
	action := km.Action(event)
	assert.Equal(t, customAction, action)
}

func TestAdd_OverloadAction(t *testing.T) {
	km := Default()
	// Add a second binding for quit.
	km.Add(ActionQuit, Binding{Key: tcell.KeyF1})

	bindings := km.Bindings(ActionQuit)
	assert.GreaterOrEqual(t, len(bindings), 2)
}

func TestAllActions_ContainsDefaults(t *testing.T) {
	km := Default()
	actions := km.AllActions()
	require.NotEmpty(t, actions)

	set := make(map[string]bool, len(actions))
	for _, a := range actions {
		set[a] = true
	}
	assert.True(t, set[ActionQuit])
	assert.True(t, set[ActionSaveWS])
	assert.True(t, set[ActionFocusLeft])
}

func TestBindings_UnknownAction_ReturnsNil(t *testing.T) {
	km := Default()
	bindings := km.Bindings("action_that_does_not_exist")
	assert.Nil(t, bindings)
}
