//go:build unix

package proc

import (
	"context"
	"os/exec"
	"sync"
	"syscall"
	"time"
)

type unixSupervisor struct {
	grace time.Duration
	mu    sync.Mutex
	pgid  int
	timer *time.Timer
	done  bool
}

func prepareSupervisor(_ context.Context, cmd *exec.Cmd, grace time.Duration) (*unixSupervisor, error) {
	s := &unixSupervisor{grace: grace}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = grace
	cmd.Cancel = func() error {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.done || s.pgid <= 0 {
			return nil
		}
		err := syscall.Kill(-s.pgid, syscall.SIGTERM)
		if s.timer == nil {
			pgid := s.pgid
			s.timer = time.AfterFunc(s.grace, func() {
				s.mu.Lock()
				finished := s.done
				s.mu.Unlock()
				if !finished {
					_ = syscall.Kill(-pgid, syscall.SIGKILL)
				}
			})
		}
		return err
	}
	return s, nil
}

func (s *unixSupervisor) Attach(cmd *exec.Cmd) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cmd.Process != nil {
		s.pgid = cmd.Process.Pid
	}
}

func (s *unixSupervisor) OnWaitDone() {
	s.mu.Lock()
	s.done = true
	pgid := s.pgid
	timer := s.timer
	s.mu.Unlock()

	if timer != nil {
		wasActive := timer.Stop()
		// If Cancel fired, ensure no grandchildren linger in the process group.
		if pgid > 0 && wasActive {
			_ = syscall.Kill(-pgid, syscall.SIGKILL)
		}
	}
}

func (s *unixSupervisor) Close() {
	s.mu.Lock()
	s.done = true
	timer := s.timer
	s.mu.Unlock()
	if timer != nil {
		timer.Stop()
	}
}
