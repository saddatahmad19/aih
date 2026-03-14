package model

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSessionState_String(t *testing.T) {
	cases := []struct {
		state SessionState
		want  string
	}{
		{StateStarting, "starting"},
		{StateRunning, "running"},
		{StateStopped, "stopped"},
		{StateCrashed, "crashed"},
		{SessionState(99), "unknown"},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want, tc.state.String(), "state=%d", tc.state)
	}
}

func TestSplitDir_Values_AreDistinct(t *testing.T) {
	dirs := map[SplitDir]bool{
		SplitLeft:  true,
		SplitRight: true,
		SplitUp:    true,
		SplitDown:  true,
	}
	assert.Len(t, dirs, 4, "all four SplitDir values must be distinct")
}

func TestRegistryEntry_ZeroValue(t *testing.T) {
	var e RegistryEntry
	assert.Empty(t, e.Command)
	assert.Nil(t, e.Args)
	assert.Nil(t, e.Env)
}

func TestToolStatus_ZeroValue(t *testing.T) {
	var s ToolStatus
	assert.False(t, s.Available)
	assert.Empty(t, s.Alias)
	assert.Nil(t, s.Err)
}

func TestPaneSpec_Fields(t *testing.T) {
	ps := PaneSpec{ID: "abc", Alias: "shell", CWD: "/tmp"}
	assert.Equal(t, "abc", ps.ID)
	assert.Equal(t, "shell", ps.Alias)
	assert.Equal(t, "/tmp", ps.CWD)
}

func TestWorkspaceSpec_EmptyTabs(t *testing.T) {
	ws := WorkspaceSpec{}
	assert.Zero(t, ws.ActiveTab)
	assert.Nil(t, ws.Tabs)
}

func TestEventKind_Values(t *testing.T) {
	// Ensure event kinds are distinct non-negative integers.
	kinds := map[EventKind]bool{
		EventPaneOutput:  true,
		EventPaneExit:    true,
		EventPaneResize:  true,
		EventCommandDone: true,
		EventRegistryMod: true,
	}
	assert.Len(t, kinds, 5)
	for k := range kinds {
		assert.GreaterOrEqual(t, int(k), 0)
	}
}
