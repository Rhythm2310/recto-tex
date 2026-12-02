// Package proc executes external tool subprocesses with strict context
// cancellation and full process-tree cleanup on Unix and Windows.
package proc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"time"
)

const defaultGracePeriod = 2 * time.Second

// Spec describes an external command invocation.
type Spec struct {
	Path        string
	Args        []string
	Dir         string
	Env         []string
	Stdin       io.Reader
	Stdout      io.Writer
	Stderr      io.Writer
	GracePeriod time.Duration
}

// Result captures the outcome of a finished command invocation.
type Result struct {
	ExitCode int
	Duration time.Duration
	Canceled bool
}

// Runner executes commands described by Spec under context control.
type Runner interface {
	Run(ctx context.Context, spec Spec) (Result, error)
}

// OSRunner executes real OS subprocesses with process-tree supervision.
type OSRunner struct{}

// NewOSRunner creates a default OSRunner.
func NewOSRunner() *OSRunner {
	return &OSRunner{}
}

// Run executes spec.Path with spec.Args directly (never via a shell) and
// terminates the entire child process tree when ctx is canceled.
func (r *OSRunner) Run(ctx context.Context, spec Spec) (Result, error) {
	if spec.Path == "" {
		return Result{}, fmt.Errorf("proc: empty executable path")
	}

	grace := spec.GracePeriod
	if grace <= 0 {
		grace = defaultGracePeriod
	}

	start := time.Now()
	// #nosec G204 -- spec.Path and spec.Args are executed directly without a shell.
	cmd := exec.CommandContext(ctx, spec.Path, spec.Args...)
	cmd.Dir = spec.Dir
	if spec.Env != nil {
		cmd.Env = spec.Env
	}
	cmd.Stdin = spec.Stdin
	cmd.Stdout = spec.Stdout
	cmd.Stderr = spec.Stderr

	supervisor, err := prepareSupervisor(ctx, cmd, grace)
	if err != nil {
		return Result{}, fmt.Errorf("proc: prepare %s: %w", spec.Path, err)
	}
	defer supervisor.Close()

	if err := cmd.Start(); err != nil {
		return Result{}, fmt.Errorf("proc: start %s: %w", spec.Path, err)
	}
	supervisor.Attach(cmd)

	waitErr := cmd.Wait()
	supervisor.OnWaitDone()
	dur := time.Since(start)

	if ctxErr := ctx.Err(); ctxErr != nil {
		code := -1
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			code = exitErr.ExitCode()
		}
		return Result{
			ExitCode: code,
			Duration: dur,
			Canceled: true,
		}, fmt.Errorf("proc: %s interrupted: %w", spec.Path, ctxErr)
	}

	if waitErr != nil {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			return Result{
				ExitCode: exitErr.ExitCode(),
				Duration: dur,
			}, nil
		}
		return Result{
			ExitCode: -1,
			Duration: dur,
		}, fmt.Errorf("proc: wait %s: %w", spec.Path, waitErr)
	}

	return Result{
		ExitCode: 0,
		Duration: dur,
	}, nil
}
