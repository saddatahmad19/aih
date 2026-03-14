package pty

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"

	"github.com/aih-project/aih/pkg/model"
	"github.com/creack/pty"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
)

// Session is a single PTY-backed CLI process with an attached terminal
// emulator. It exposes:
//   - Send()   — push bytes toward the running process
//   - Resize() — propagate terminal window resize
//   - Close()  — graceful/forceful shutdown
//
// Output events are delivered asynchronously via the OnOutput callback so
// the UI can queue a redraw without blocking the reader goroutine.
type Session struct {
	// Immutable identity
	ID       string
	ToolName string
	Alias    string

	// Mutable state (guarded by mu)
	mu        sync.Mutex
	state     model.SessionState
	startTime time.Time
	pid       int

	// Process & PTY
	cmd       *exec.Cmd
	ptsMaster *os.File
	ctx       context.Context
	cancel    context.CancelFunc

	// Terminal emulator (thread-safe internally)
	emulator *Emulator

	// Input queue: buffered so the UI never blocks on a slow write.
	inputCh chan []byte

	// Lifecycle signals
	closedOnce sync.Once
	doneCh     chan struct{}

	// Callbacks (set before Start; not guarded — write once, read many)
	OnOutput func(sessionID string)          // called after each PTY read batch
	OnExit   func(sessionID string, code int) // called when process exits
}

// NewSession constructs a Session but does NOT start it yet.
// cols/rows define the initial terminal dimensions.
func NewSession(
	alias, toolName, command string,
	args, envVars []string,
	cwd string,
	cols, rows int,
) (*Session, error) {
	if command == "" {
		return nil, fmt.Errorf("command must not be empty")
	}
	ctx, cancel := context.WithCancel(context.Background())

	cmd := exec.CommandContext(ctx, command, args...)

	// Build environment: inherit host env, then overlay tool-specific vars,
	// then ensure sane terminal settings.
	env := make([]string, len(os.Environ()))
	copy(env, os.Environ())
	env = append(env, envVars...)
	env = append(env,
		"TERM=xterm-256color",
		"COLORTERM=truecolor",
		"LANG=en_US.UTF-8",
	)
	cmd.Env = env

	if cwd != "" {
		cmd.Dir = expandHome(cwd)
	}

	s := &Session{
		ID:       uuid.New().String(),
		ToolName: toolName,
		Alias:    alias,
		state:    model.StateStarting,
		cmd:      cmd,
		emulator: NewEmulator(cols, rows),
		inputCh:  make(chan []byte, 512),
		doneCh:   make(chan struct{}),
		ctx:      ctx,
		cancel:   cancel,
	}
	return s, nil
}

// Start spawns the PTY process and begins all background goroutines.
// It is idempotent: calling it more than once returns an error.
func (s *Session) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.ptsMaster != nil {
		return fmt.Errorf("session %s already started", s.ID)
	}

	cols, rows := s.emulator.Size()
	ptsMaster, err := pty.StartWithSize(s.cmd, &pty.Winsize{
		Rows: uint16(rows),
		Cols: uint16(cols),
	})
	if err != nil {
		s.state = model.StateCrashed
		return fmt.Errorf("pty start (%s): %w", s.ToolName, err)
	}

	s.ptsMaster = ptsMaster
	s.startTime = time.Now()
	if s.cmd.Process != nil {
		s.pid = s.cmd.Process.Pid
	}
	s.state = model.StateRunning

	go s.readLoop()
	go s.writeLoop()
	go s.monitorLoop()

	log.Debug().
		Str("session", s.ID).
		Str("tool", s.ToolName).
		Int("pid", s.pid).
		Int("cols", cols).
		Int("rows", rows).
		Msg("PTY session started")

	return nil
}

// readLoop drains the PTY master, feeds bytes into the emulator, then
// notifies via OnOutput. Exits when the fd is closed or returns EOF.
func (s *Session) readLoop() {
	buf := make([]byte, 32*1024)
	for {
		n, err := s.ptsMaster.Read(buf)
		if n > 0 {
			s.emulator.Write(buf[:n])
			if s.OnOutput != nil {
				s.OnOutput(s.ID)
			}
		}
		if err != nil {
			if err != io.EOF {
				log.Debug().
					Err(err).
					Str("session", s.ID).
					Msg("PTY read error")
			}
			return
		}
	}
}

// writeLoop serialises all writes to the PTY master file descriptor.
func (s *Session) writeLoop() {
	for {
		select {
		case data := <-s.inputCh:
			s.mu.Lock()
			fd := s.ptsMaster
			s.mu.Unlock()
			if fd != nil {
				if _, err := fd.Write(data); err != nil {
					log.Debug().
						Err(err).
						Str("session", s.ID).
						Msg("PTY write error")
				}
			}
		case <-s.doneCh:
			return
		}
	}
}

// monitorLoop waits for the child process to exit and updates state.
func (s *Session) monitorLoop() {
	defer close(s.doneCh)

	err := s.cmd.Wait()

	exitCode := 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			if ws, ok := exitErr.Sys().(syscall.WaitStatus); ok {
				exitCode = ws.ExitStatus()
			}
		}
	}

	s.mu.Lock()
	if exitCode != 0 {
		s.state = model.StateCrashed
	} else {
		s.state = model.StateStopped
	}
	s.mu.Unlock()

	log.Debug().
		Str("session", s.ID).
		Int("exit_code", exitCode).
		Msg("PTY session exited")

	if s.OnExit != nil {
		s.OnExit(s.ID, exitCode)
	}
}

// Send enqueues input bytes for delivery to the PTY. Non-blocking: if the
// input channel is full, the data is dropped and a warning is logged.
func (s *Session) Send(data []byte) {
	if len(data) == 0 {
		return
	}
	// Make a copy so the caller's buffer can be reused immediately.
	cp := make([]byte, len(data))
	copy(cp, data)
	select {
	case s.inputCh <- cp:
	default:
		log.Warn().
			Str("session", s.ID).
			Int("dropped_bytes", len(data)).
			Msg("input channel full; dropping bytes")
	}
}

// Resize propagates a terminal dimension change to both the OS PTY and the
// emulator virtual screen. Safe to call from any goroutine.
func (s *Session) Resize(cols, rows int) error {
	if cols <= 0 || rows <= 0 {
		return nil
	}
	s.mu.Lock()
	fd := s.ptsMaster
	s.mu.Unlock()

	if fd != nil {
		if err := pty.Setsize(fd, &pty.Winsize{
			Rows: uint16(rows),
			Cols: uint16(cols),
		}); err != nil {
			return fmt.Errorf("pty setsize: %w", err)
		}
	}
	s.emulator.Resize(cols, rows)
	return nil
}

// Close terminates the session gracefully, then forcefully if needed.
func (s *Session) Close() {
	s.closedOnce.Do(func() {
		s.cancel()

		s.mu.Lock()
		fd := s.ptsMaster
		proc := s.cmd.Process
		s.mu.Unlock()

		// Send SIGTERM; give process 500 ms to exit cleanly.
		if proc != nil {
			_ = proc.Signal(syscall.SIGTERM)
			select {
			case <-s.doneCh:
			case <-time.After(500 * time.Millisecond):
				_ = proc.Kill()
			}
		}

		if fd != nil {
			_ = fd.Close()
		}

		s.mu.Lock()
		s.state = model.StateStopped
		s.mu.Unlock()

		log.Debug().Str("session", s.ID).Msg("PTY session closed")
	})
}

// State returns the current lifecycle state (thread-safe).
func (s *Session) State() model.SessionState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

// Meta returns a snapshot of session metadata for display/persistence.
func (s *Session) Meta() model.SessionMeta {
	s.mu.Lock()
	defer s.mu.Unlock()
	return model.SessionMeta{
		ID:        s.ID,
		ToolName:  s.ToolName,
		Alias:     s.Alias,
		PID:       s.pid,
		StartTime: s.startTime,
		State:     s.state,
	}
}

// Emulator returns the terminal emulator (read-only use expected by callers).
func (s *Session) Emulator() *Emulator {
	return s.emulator
}

// Done returns a channel that is closed when the session process exits.
func (s *Session) Done() <-chan struct{} {
	return s.doneCh
}

// ----------------------------------------------------------------------------
// Helpers
// ----------------------------------------------------------------------------

func expandHome(path string) string {
	if len(path) >= 2 && path[:2] == "~/" {
		home, _ := os.UserHomeDir()
		return home + path[1:]
	}
	if path == "~" {
		home, _ := os.UserHomeDir()
		return home
	}
	return path
}
