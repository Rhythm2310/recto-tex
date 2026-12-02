package manifest_test

import (
	"errors"
	"testing"

	"github.com/Rhythm2310/recto-tex/pkg/manifest"
)

func TestDefaultProjectConfigIsValid(t *testing.T) {
	cfg := manifest.DefaultProjectConfig()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("DefaultProjectConfig().Validate() unexpected error: %v", err)
	}
	if cfg.Schema != 1 {
		t.Fatalf("expected Schema=1, got %d", cfg.Schema)
	}
	if cfg.Project.OutputDir != "." {
		t.Fatalf("expected OutputDir='.', got %q", cfg.Project.OutputDir)
	}
	if !cfg.Build.SyncTeX {
		t.Fatal("expected Build.SyncTeX=true by default")
	}
	if cfg.Build.ShellEscape {
		t.Fatal("expected Build.ShellEscape=false by default")
	}
	if cfg.Build.MaxPasses != 6 {
		t.Fatalf("expected Build.MaxPasses=6, got %d", cfg.Build.MaxPasses)
	}
	if cfg.Toolchain.Mode != manifest.ToolchainManaged {
		t.Fatalf("expected Toolchain.Mode=%q, got %q", manifest.ToolchainManaged, cfg.Toolchain.Mode)
	}
	if cfg.Toolchain.TinyTeXVersion != manifest.DefaultTinyTeXVersion {
		t.Fatalf("expected TinyTeXVersion=%q, got %q", manifest.DefaultTinyTeXVersion, cfg.Toolchain.TinyTeXVersion)
	}
	if cfg.Watch.DebounceMs != 150 {
		t.Fatalf("expected Watch.DebounceMs=150, got %d", cfg.Watch.DebounceMs)
	}
}

func TestProjectConfigValidateRejectsInvalidValues(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*manifest.ProjectConfig)
	}{
		{
			name:   "unsupported schema",
			mutate: func(c *manifest.ProjectConfig) { c.Schema = 2 },
		},
		{
			name:   "max_passes zero",
			mutate: func(c *manifest.ProjectConfig) { c.Build.MaxPasses = 0 },
		},
		{
			name:   "max_passes above 15",
			mutate: func(c *manifest.ProjectConfig) { c.Build.MaxPasses = 16 },
		},
		{
			name:   "invalid toolchain mode",
			mutate: func(c *manifest.ProjectConfig) { c.Toolchain.Mode = "custom" },
		},
		{
			name:   "negative watch debounce",
			mutate: func(c *manifest.ProjectConfig) { c.Watch.DebounceMs = -1 },
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := manifest.DefaultProjectConfig()
			tc.mutate(&cfg)
			err := cfg.Validate()
			if err == nil {
				t.Fatalf("expected validation error for %s, got nil", tc.name)
			}
			if !errors.Is(err, manifest.ErrInvalidConfig) {
				t.Fatalf("expected ErrInvalidConfig, got %v", err)
			}
			if code := manifest.ExitCode(err); code != manifest.ExitCodeUsage {
				t.Fatalf("expected exit code %d, got %d", manifest.ExitCodeUsage, code)
			}
		})
	}
}

func TestLockfileValidateAndExitCodes(t *testing.T) {
	lf := manifest.DefaultLockfile()
	lf.Packages = []manifest.LockedPackage{
		{Name: "pgf", Revision: 73501, Reason: "tikz.sty", Font: false},
	}
	if err := lf.Validate(); err != nil {
		t.Fatalf("unexpected lockfile validation error: %v", err)
	}

	badSchema := lf
	badSchema.Schema = 99
	if err := badSchema.Validate(); !errors.Is(err, manifest.ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for bad lockfile schema, got %v", err)
	}

	emptyPkg := lf
	emptyPkg.Packages = []manifest.LockedPackage{{Name: ""}}
	if err := emptyPkg.Validate(); !errors.Is(err, manifest.ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for empty package name, got %v", err)
	}

	if got := manifest.ExitCode(nil); got != manifest.ExitCodeOK {
		t.Fatalf("expected ExitCode(nil)=%d, got %d", manifest.ExitCodeOK, got)
	}
	if got := manifest.ExitCode(manifest.ErrCompilationFailed); got != manifest.ExitCodeCompile {
		t.Fatalf("expected ExitCode(ErrCompilationFailed)=%d, got %d", manifest.ExitCodeCompile, got)
	}
	if got := manifest.ExitCode(manifest.ErrOffline); got != manifest.ExitCodeBootstrap {
		t.Fatalf("expected ExitCode(ErrOffline)=%d, got %d", manifest.ExitCodeBootstrap, got)
	}
	if got := manifest.ExitCode(manifest.ErrOscillation); got != manifest.ExitCodeConvergence {
		t.Fatalf("expected ExitCode(ErrOscillation)=%d, got %d", manifest.ExitCodeConvergence, got)
	}
}
