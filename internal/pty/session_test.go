package pty

import (
	"os/exec"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// skipIfNoPTY skips the test if the environment cannot support PTYs
// (e.g. CI containers without a controlling terminal).
func skipIfNoPTY(t *testing.T) {
	t.Helper()
	if exec.Command("true").Run() != nil {
		t.Skip("PTY tests require a functional OS environment")
	}
}

func TestNewSession_MissingCommand(t *testing.T) {
	_, err := NewSession("alias", "tool", "", nil, nil, "", 80, 24)
	assert.Error(t, err, "empty command should return an error")
}

func TestNewSession_ValidParams(t *testing.T) {
	s, err := NewSession("sh", "sh", "sh", nil, nil, "", 80, 24)
	require.NoError(t, err)
	assert.Equal(t, "sh", s.Alias)
	assert.Equal(t, "sh", s.ToolName)
	assert.NotEmpty(t, s.ID, "session ID should be a non-empty UUID")
}

func TestSession_StartAndClose(t *testing.T) {
	skipIfNoPTY(t)

	s, err := NewSession("sh", "sh", "sh", nil, nil, "", 80, 24)
	require.NoError(t, err)

	require.NoError(t, s.Start())

	// Give the shell a moment to initialise.
	time.Sleep(50 * time.Millisecond)

	s.Close()

	// After Close(), Done channel should be closed promptly.
	select {
	case <-s.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("session did not terminate within timeout")
	}
}

func TestSession_DoubleStart_ReturnsError(t *testing.T) {
	skipIfNoPTY(t)

	s, err := NewSession("sh", "sh", "sh", nil, nil, "", 80, 24)
	require.NoError(t, err)
	require.NoError(t, s.Start())
	defer s.Close()

	err = s.Start()
	assert.Error(t, err, "second Start() call should fail")
}

func TestSession_Send_EchoRoundTrip(t *testing.T) {
	skipIfNoPTY(t)

	var output []byte
	outputReady := make(chan struct{}, 1)

	s, err := NewSession("sh", "sh", "sh", nil, nil, "", 80, 24)
	require.NoError(t, err)

	s.OnOutput = func(_ string) {
		select {
		case outputReady <- struct{}{}:
		default:
		}
	}

	require.NoError(t, s.Start())
	defer s.Close()

	// Send an echo command.
	time.Sleep(100 * time.Millisecond) // allow shell prompt to appear
	s.Send([]byte("echo HELLO_WORLD\r"))

	// Wait for at least one output event.
	select {
	case <-outputReady:
	case <-time.After(3 * time.Second):
		t.Fatal("no output received within timeout")
	}

	// Give the emulator a tick to ingest the data.
	time.Sleep(100 * time.Millisecond)

	// Check the emulator screen contains our text somewhere.
	snap := s.Emulator().Snapshot()
	found := false
	for _, row := range snap {
		line := ""
		for _, cell := range row {
			if cell.Char != 0 && cell.Char != ' ' {
				line += string(cell.Char)
			}
		}
		if containsSubstring(line, "HELLO_WORLD") {
			found = true
			break
		}
	}
	_ = output
	assert.True(t, found, "expected to find HELLO_WORLD in emulator screen")
}

func TestSession_Resize(t *testing.T) {
	skipIfNoPTY(t)

	s, err := NewSession("sh", "sh", "sh", nil, nil, "", 80, 24)
	require.NoError(t, err)
	require.NoError(t, s.Start())
	defer s.Close()

	// Resize should not error.
	require.NoError(t, s.Resize(120, 40))

	cols, rows := s.Emulator().Size()
	assert.Equal(t, 120, cols)
	assert.Equal(t, 40, rows)
}

func TestSession_Resize_BeforeStart_NoError(t *testing.T) {
	s, err := NewSession("sh", "sh", "sh", nil, nil, "", 80, 24)
	require.NoError(t, err)
	// Resize before Start should be a no-op (no PTY fd yet).
	assert.NoError(t, s.Resize(132, 50))
}

func TestSession_Meta(t *testing.T) {
	skipIfNoPTY(t)

	s, err := NewSession("myalias", "mytool", "sh", nil, nil, "", 80, 24)
	require.NoError(t, err)
	require.NoError(t, s.Start())
	defer s.Close()

	time.Sleep(50 * time.Millisecond)
	meta := s.Meta()
	assert.Equal(t, s.ID, meta.ID)
	assert.Equal(t, "myalias", meta.Alias)
	assert.Equal(t, "mytool", meta.ToolName)
	assert.Positive(t, meta.PID)
}

func TestSession_OnExit_Called(t *testing.T) {
	skipIfNoPTY(t)

	exitCh := make(chan int, 1)
	s, err := NewSession("sh", "sh", "sh", nil, nil, "", 80, 24)
	require.NoError(t, err)

	s.OnExit = func(_ string, code int) {
		exitCh <- code
	}

	require.NoError(t, s.Start())

	// Send exit command.
	time.Sleep(100 * time.Millisecond)
	s.Send([]byte("exit 0\r"))

	select {
	case code := <-exitCh:
		assert.Equal(t, 0, code)
	case <-time.After(5 * time.Second):
		t.Fatal("OnExit was not called within timeout")
	}
}

// ─── helpers ─────────────────────────────────────────────────────────────────

func containsSubstring(s, sub string) bool {
	if len(sub) == 0 {
		return true
	}
	for i := 0; i <= len(s)-len(sub); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
