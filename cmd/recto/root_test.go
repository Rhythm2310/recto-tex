package main

import (
	"bytes"
	"context"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Rhythm2310/recto-tex/pkg/manifest"
)

func TestExecuteVersionAndHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Execute(context.Background(), []string{"--version"}, func(string) string { return "" }, strings.NewReader(""), &stdout, &stderr)
	if code != manifest.ExitCodeOK {
		t.Fatalf("--version exit code = %d, want 0 (stderr: %s)", code, stderr.String())
	}
	out := stdout.String()
	if !strings.Contains(out, "recto") || !strings.Contains(out, runtime.Version()) || !strings.Contains(out, manifest.DefaultTinyTeXVersion) {
		t.Fatalf("unexpected --version output: %q", out)
	}

	stdout.Reset()
	stderr.Reset()
	code = Execute(context.Background(), []string{"--help"}, func(string) string { return "" }, strings.NewReader(""), &stdout, &stderr)
	if code != manifest.ExitCodeOK {
		t.Fatalf("--help exit code = %d, want 0", code)
	}
	help := stdout.String()
	for _, sub := range []string{"build", "watch", "init", "doctor", "clean", "pkg"} {
		if !strings.Contains(help, sub) {
			t.Fatalf("expected subcommand %q in --help output:\n%s", sub, help)
		}
	}
}

func TestExecuteExitCodesAndStubs(t *testing.T) {
	var stdout, stderr bytes.Buffer

	// Unknown flag -> exit 2
	code := Execute(context.Background(), []string{"--nonexistent-flag"}, func(string) string { return "" }, strings.NewReader(""), &stdout, &stderr)
	if code != manifest.ExitCodeUsage {
		t.Fatalf("unknown flag exit code = %d, want %d", code, manifest.ExitCodeUsage)
	}

	// Missing explicit --config -> exit 2
	stdout.Reset()
	stderr.Reset()
	missingCfg := filepath.Join(t.TempDir(), "missing.toml")
	code = Execute(context.Background(), []string{"--config", missingCfg, "build"}, func(string) string { return "" }, strings.NewReader(""), &stdout, &stderr)
	if code != manifest.ExitCodeUsage {
		t.Fatalf("missing --config exit code = %d, want %d (stderr: %s)", code, manifest.ExitCodeUsage, stderr.String())
	}

	// Canceled context -> exit 130
	stdout.Reset()
	stderr.Reset()
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	code = Execute(canceledCtx, []string{"build"}, func(string) string { return "" }, strings.NewReader(""), &stdout, &stderr)
	if code != manifest.ExitCodeInterrupted {
		t.Fatalf("canceled context exit code = %d, want %d", code, manifest.ExitCodeInterrupted)
	}

	// Subcommand stub notice -> clean non-panic unimplemented error
	for _, args := range [][]string{
		{"build"},
		{"watch"},
		{"init"},
		{"doctor"},
		{"clean"},
		{"pkg", "sync"},
	} {
		stdout.Reset()
		stderr.Reset()
		code = Execute(context.Background(), args, func(string) string { return "" }, strings.NewReader(""), &stdout, &stderr)
		if code != manifest.ExitCodeUsage {
			t.Fatalf("stub %v exit code = %d, want %d", args, code, manifest.ExitCodeUsage)
		}
		if !strings.Contains(strings.ToLower(stderr.String()), "not yet implemented") {
			t.Fatalf("expected clean unimplemented notice for %v, got %q", args, stderr.String())
		}
	}
}
