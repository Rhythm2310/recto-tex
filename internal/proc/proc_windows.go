//go:build windows

package proc

import (
	"context"
	"os/exec"
	"strconv"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type windowsSupervisor struct {
	ctx      context.Context
	mu       sync.Mutex
	job      windows.Handle
	pid      int
	attached bool
	closed   bool
}

func prepareSupervisor(ctx context.Context, cmd *exec.Cmd, grace time.Duration) (*windowsSupervisor, error) {
	s := &windowsSupervisor{ctx: ctx}

	job, err := windows.CreateJobObject(nil, nil)
	if err == nil && job != 0 {
		info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{
			BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{
				LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE,
			},
		}
		if _, setErr := windows.SetInformationJobObject(
			job,
			windows.JobObjectExtendedLimitInformation,
			uintptr(unsafe.Pointer(&info)),
			uint32(unsafe.Sizeof(info)),
		); setErr == nil {
			s.job = job
		} else {
			_ = windows.CloseHandle(job)
		}
	}

	cmd.SysProcAttr = &windows.SysProcAttr{
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP,
	}
	cmd.WaitDelay = grace
	cmd.Cancel = func() error {
		return s.terminateTree()
	}
	return s, nil
}

func (s *windowsSupervisor) Attach(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	pid := cmd.Process.Pid

	s.mu.Lock()
	s.pid = pid
	job := s.job
	s.mu.Unlock()

	if job != 0 {
		procHandle, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(pid))
		if err == nil {
			assignErr := windows.AssignProcessToJobObject(job, procHandle)
			_ = windows.CloseHandle(procHandle)
			if assignErr == nil {
				s.mu.Lock()
				s.attached = true
				s.mu.Unlock()
			}
		}
	}

	// Handle cancellation that occurred between cmd.Start() and Attach().
	if s.ctx.Err() != nil {
		_ = s.terminateTree()
	}
}

func (s *windowsSupervisor) terminateTree() error {
	s.mu.Lock()
	job := s.job
	attached := s.attached
	pid := s.pid
	s.mu.Unlock()

	if job != 0 && attached {
		if err := windows.TerminateJobObject(job, 1); err == nil {
			return nil
		}
	}

	if pid > 0 {
		// Fallback when Job Object creation or attachment is blocked by a nested environment.
		// #nosec G204 -- pid is an integer process ID passed directly without shell expansion.
		return exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid)).Run()
	}
	return nil
}

func (s *windowsSupervisor) OnWaitDone() {}

func (s *windowsSupervisor) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	job := s.job
	s.job = 0
	s.mu.Unlock()

	if job != 0 {
		_ = windows.CloseHandle(job)
	}
}
