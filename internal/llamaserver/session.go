package llamaserver

import (
	"context"
	"fmt"
	"reflect"
	"sync"
)

// Session holds only a server started through this instance. A lease prevents
// the settings window from stopping a process underneath an active translation.
type Session struct {
	mu       sync.Mutex
	manager  Manager
	current  ManagedServer
	settings LaunchConfig
	stop     func(context.Context) error
	leased   bool
	pinned   bool
}

func NewSession(manager Manager) *Session {
	if manager == nil {
		manager = NewManager()
	}
	return &Session{manager: manager}
}

// Only the presence of a preset affects whether launch defaults are inherited.
// Renaming a preset, changing the readiness timeout or toggling keep-alive
// doesn't change the process that is already running.
func sameLaunch(a, b LaunchConfig) bool {
	if a.Profile != "" && b.Profile != "" {
		a.Profile, b.Profile = "", ""
	}
	a.KeepAlive, b.KeepAlive = false, false
	a.LoadTimeout, b.LoadTimeout = 0, 0
	return reflect.DeepEqual(a, b)
}

func (s *Session) NeedsRestart(c LaunchConfig) bool {
	if !s.mu.TryLock() {
		return false
	}
	defer s.mu.Unlock()
	return s.stop != nil && !s.current.Exited() && !sameLaunch(c, s.settings)
}

func (s *Session) Ensure(ctx context.Context, c LaunchConfig) (ManagedServer, func(context.Context) error, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.leased {
		return ManagedServer{}, nil, fmt.Errorf("local server is busy")
	}
	if err := ctx.Err(); err != nil {
		return ManagedServer{}, nil, err
	}
	// Keep the shutdown handle even when the GUI asks to stay loaded.
	keep := c.KeepAlive
	c.KeepAlive = false
	if s.stop != nil {
		if !s.current.Exited() && sameLaunch(c, s.settings) {
			if err := s.check(ctx); err != nil {
				return ManagedServer{}, nil, err
			}
			s.leased = true
			return s.current, s.release(keep), nil
		}
		if err := s.stopLocked(ctx); err != nil {
			return ManagedServer{}, nil, err
		}
	}
	server, stop, err := s.manager.Ensure(ctx, c)
	if err != nil {
		return ManagedServer{}, nil, err
	}
	if !server.Owned {
		return server, func(context.Context) error { return nil }, nil
	}
	s.current, s.settings, s.stop, s.leased = server, c, stop, true
	return server, s.release(keep), nil
}

func (s *Session) check(ctx context.Context) error {
	status, err := Probe(ctx, s.current.BaseURL)
	if err != nil {
		return err
	}
	return validateStatus(status, s.current.Config.ModelAlias)
}

func (s *Session) release(keep bool) func(context.Context) error {
	var once sync.Once
	var err error
	return func(ctx context.Context) error {
		once.Do(func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.leased = false
			if !keep && !s.pinned {
				err = s.stopLocked(ctx)
			}
		})
		return err
	}
}

func (s *Session) Start(ctx context.Context, c LaunchConfig) (ManagedServer, error) {
	if c.Mode != ModeStart {
		return ManagedServer{}, fmt.Errorf("external servers cannot be started here")
	}
	c.KeepAlive = true
	server, release, err := s.Ensure(ctx, c)
	if err != nil {
		return ManagedServer{}, err
	}
	s.mu.Lock()
	s.pinned = true
	s.mu.Unlock()
	return server, release(ctx)
}

func (s *Session) Stop(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.leased {
		return fmt.Errorf("stop the translation first")
	}
	return s.stopLocked(ctx)
}

func (s *Session) stopLocked(ctx context.Context) error {
	if s.stop == nil {
		return nil
	}
	var err error
	if !s.current.Exited() {
		err = s.stop(ctx)
	}
	s.stop = nil
	s.pinned = false
	s.current = ManagedServer{}
	return err
}

func (s *Session) Current() (ManagedServer, bool) {
	if !s.mu.TryLock() {
		return ManagedServer{}, false
	}
	defer s.mu.Unlock()
	return s.current, s.stop != nil && !s.current.Exited()
}

func (s ManagedServer) Exited() bool {
	select {
	case <-s.done:
		return true
	default:
		return false
	}
}
