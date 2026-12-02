package proc_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Rhythm2310/recto-tex/internal/proc"
)

func TestHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") != "1" {
		return
	}
	mode := os.Getenv("RECTO_HELPER_MODE")
	switch mode {
	case "echo":
		_, _ = fmt.Fprintln(os.Stdout, strings.Join(os.Args[len(os.Args)-2:], "|"))
		_, _ = fmt.Fprintln(os.Stderr, "err-line")
		os.Exit(0)
	case "exit7":
		os.Exit(7)
	case "parent":
		pidFile := os.Getenv("RECTO_GRANDCHILD_PID_FILE")
		// #nosec G204,G702 -- TestHelperProcess re-invokes the test binary itself.
		cmd := exec.Command(os.Args[0], "-test.run=TestHelperProcess")
		cmd.Env = append(os.Environ(), "GO_WANT_HELPER_PROCESS=1", "RECTO_HELPER_MODE=grandchild", "RECTO_GRANDCHILD_PID_FILE="+pidFile)
		if err := cmd.Start(); err != nil {
			fmt.Fprintf(os.Stderr, "start grandchild: %v\n", err)
			os.Exit(2)
		}
		time.Sleep(60 * time.Second)
		os.Exit(0)
	case "grandchild":
		pidFile := os.Getenv("RECTO_GRANDCHILD_PID_FILE")
		// #nosec G703 -- pidFile is created inside t.TempDir() by the test.
		if err := os.WriteFile(filepath.Clean(pidFile), []byte(strconv.Itoa(os.Getpid())), 0o600); err != nil {
			os.Exit(3)
		}
		time.Sleep(60 * time.Second)
		os.Exit(0)
	default:
		os.Exit(1)
	}
}

func helperSpec(dir, mode string, extraEnv []string, extraArgs ...string) proc.Spec {
	exe, _ := os.Executable()
	args := append([]string{"-test.run=TestHelperProcess"}, extraArgs...)
	env := append(os.Environ(),
		"GO_WANT_HELPER_PROCESS=1",
		"RECTO_HELPER_MODE="+mode,
	)
	env = append(env, extraEnv...)
	return proc.Spec{
		Path: exe,
		Args: args,
		Dir:  dir,
		Env:  env,
	}
}

func TestOSRunnerCapturesOutputAndExitCode(t *testing.T) {
	dirWithSpace := filepath.Join(t.TempDir(), "dir with spaces")
	if err := os.MkdirAll(dirWithSpace, 0o750); err != nil {
		t.Fatal(err)
	}

	runner := proc.NewOSRunner()
	var stdout, stderr bytes.Buffer
	spec := helperSpec(dirWithSpace, "echo", nil, "arg one", "arg two")
	spec.Stdout = &stdout
	spec.Stderr = &stderr

	res, err := runner.Run(context.Background(), spec)
	if err != nil {
		t.Fatalf("Run() echo unexpected error: %v", err)
	}
	if res.ExitCode != 0 {
		t.Fatalf("ExitCode = %d, want 0", res.ExitCode)
	}
	if got := strings.TrimSpace(stdout.String()); got != "arg one|arg two" {
		t.Fatalf("stdout = %q, want %q", got, "arg one|arg two")
	}
	if got := strings.TrimSpace(stderr.String()); got != "err-line" {
		t.Fatalf("stderr = %q, want %q", got, "err-line")
	}

	res, err = runner.Run(context.Background(), helperSpec(dirWithSpace, "exit7", nil))
	if err != nil {
		t.Fatalf("Run() exit7 unexpected transport error: %v", err)
	}
	if res.ExitCode != 7 {
		t.Fatalf("ExitCode = %d, want 7", res.ExitCode)
	}
}

func TestOSRunnerKillsProcessTreeOnCancel(t *testing.T) {
	tmpDir := t.TempDir()
	pidFile := filepath.Join(tmpDir, "grandchild.pid")

	runner := proc.NewOSRunner()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	spec := helperSpec(tmpDir, "parent", []string{"RECTO_GRANDCHILD_PID_FILE=" + pidFile})
	spec.GracePeriod = 150 * time.Millisecond

	type runOutcome struct {
		res proc.Result
		err error
	}
	doneCh := make(chan runOutcome, 1)
	go func() {
		res, err := runner.Run(ctx, spec)
		doneCh <- runOutcome{res: res, err: err}
	}()

	// Wait for grandchild to write its PID and confirm it's alive.
	var grandchildPID int
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		// #nosec G304 -- pidFile is created inside t.TempDir() by the test.
		data, err := os.ReadFile(filepath.Clean(pidFile))
		if err == nil && len(strings.TrimSpace(string(data))) > 0 {
			pid, convErr := strconv.Atoi(strings.TrimSpace(string(data)))
			if convErr == nil && pid > 0 {
				grandchildPID = pid
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	if grandchildPID == 0 {
		t.Fatal("timed out waiting for grandchild PID file")
	}
	if !isProcessAlive(grandchildPID) {
		t.Fatalf("expected grandchild PID %d to be alive before cancel", grandchildPID)
	}

	cancelStart := time.Now()
	cancel()

	select {
	case out := <-doneCh:
		elapsed := time.Since(cancelStart)
		if elapsed >= time.Second {
			t.Fatalf("cancellation took %v (>= 1s)", elapsed)
		}
		if !out.res.Canceled && !errors.Is(out.err, context.Canceled) {
			t.Fatalf("expected canceled result/error, got res=%+v err=%v", out.res, out.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run() did not return promptly after context cancel")
	}

	// Verify grandchild process terminated (zero orphans).
	deadDeadline := time.Now().Add(800 * time.Millisecond)
	for time.Now().Before(deadDeadline) {
		if !isProcessAlive(grandchildPID) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("orphan grandchild process %d is still alive after cancellation", grandchildPID)
}
