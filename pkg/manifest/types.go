// Package manifest defines the schemas, defaults, validation rules, and
// exit-code-mapped domain errors for recto.toml and recto.lock.
package manifest

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

const (
	// CurrentSchema is the supported schema version for recto.toml and recto.lock.
	CurrentSchema = 1

	// DefaultTinyTeXVersion is the pinned default TinyTeX release tag.
	DefaultTinyTeXVersion = "v2026.12"

	// DefaultTeXLiveYear is the TeX Live release year matching DefaultTinyTeXVersion.
	DefaultTeXLiveYear = 2026

	// DefaultRepository is the default CTAN mirror URL.
	DefaultRepository = "https://mirror.ctan.org/systems/texlive/tlnet"

	// MinPasses and MaxPasses bound [build].max_passes per SPEC.md §3.4.
	MinPasses = 1
	MaxPasses = 15
)

// ToolchainMode selects how Recto discovers or provisions LuaLaTeX.
type ToolchainMode string

const (
	ToolchainManaged ToolchainMode = "managed"
	ToolchainAuto    ToolchainMode = "auto"
	ToolchainSystem  ToolchainMode = "system"
)

// Deterministic CLI exit codes defined in SPEC.md §6.1.
const (
	ExitCodeOK          = 0
	ExitCodeCompile     = 1
	ExitCodeUsage       = 2
	ExitCodeBootstrap   = 3
	ExitCodeConvergence = 4
	ExitCodeInterrupted = 130
)

// Typed sentinel errors for deterministic exit-code translation in cmd/recto.
var (
	ErrCompilationFailed = &CodedError{Code: ExitCodeCompile, Msg: "compilation failed"}
	ErrStrictWarnings    = &CodedError{Code: ExitCodeCompile, Msg: "strict mode warning limit failed"}
	ErrCLI               = &CodedError{Code: ExitCodeUsage, Msg: "invalid command arguments"}
	ErrInvalidConfig     = &CodedError{Code: ExitCodeUsage, Msg: "invalid configuration"}
	ErrEntryNotFound     = &CodedError{Code: ExitCodeUsage, Msg: "entry .tex file not found"}
	ErrNotImplemented    = &CodedError{Code: ExitCodeUsage, Msg: "command not yet implemented"}
	ErrBootstrap         = &CodedError{Code: ExitCodeBootstrap, Msg: "toolchain bootstrap failed"}
	ErrChecksumMismatch  = &CodedError{Code: ExitCodeBootstrap, Msg: "archive checksum mismatch"}
	ErrPathTraversal     = &CodedError{Code: ExitCodeBootstrap, Msg: "unsafe archive path"}
	ErrOffline           = &CodedError{Code: ExitCodeBootstrap, Msg: "missing dependency in offline mode"}
	ErrFrozenLockfile    = &CodedError{Code: ExitCodeBootstrap, Msg: "lockfile out of sync in frozen mode"}
	ErrUnresolvablePkg   = &CodedError{Code: ExitCodeBootstrap, Msg: "package could not be resolved"}
	ErrNonConvergence    = &CodedError{Code: ExitCodeConvergence, Msg: "document did not converge"}
	ErrOscillation       = &CodedError{Code: ExitCodeConvergence, Msg: "auxiliary state oscillation detected"}
)

// CodedError associates a domain error with a deterministic Recto exit code.
type CodedError struct {
	Code int
	Msg  string
	Err  error
}

func (e *CodedError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %v", e.Msg, e.Err)
	}
	return e.Msg
}

func (e *CodedError) Unwrap() error {
	return e.Err
}

// WrapCode wraps a sentinel CodedError (or arbitrary error) with context while
// preserving errors.Is matching and deterministic ExitCode extraction.
func WrapCode(sentinel *CodedError, contextMsg string, cause error) error {
	if cause == nil {
		return fmt.Errorf("%s: %w", contextMsg, sentinel)
	}
	return fmt.Errorf("%s: %w: %w", contextMsg, sentinel, cause)
}

// ExitCode maps any error to its Recto process exit code.
func ExitCode(err error) int {
	if err == nil {
		return ExitCodeOK
	}
	if errors.Is(err, context.Canceled) {
		return ExitCodeInterrupted
	}
	var coded *CodedError
	if errors.As(err, &coded) {
		return coded.Code
	}
	return ExitCodeCompile
}

// ProjectConfig represents the human-authored recto.toml schema.
type ProjectConfig struct {
	Schema    int             `toml:"schema"`
	Project   ProjectSection  `toml:"project"`
	Build     BuildSection    `toml:"build"`
	Toolchain ToolchainConfig `toml:"toolchain"`
	Fonts     FontsConfig     `toml:"fonts"`
	Packages  PackagesConfig  `toml:"packages"`
	Watch     WatchConfig     `toml:"watch"`
}

type ProjectSection struct {
	Entry     string `toml:"entry"`
	OutputDir string `toml:"output_dir"`
	Jobname   string `toml:"jobname"`
}

type BuildSection struct {
	SyncTeX     bool `toml:"synctex"`
	ShellEscape bool `toml:"shell_escape"`
	KeepLogs    bool `toml:"keep_logs"`
	Strict      bool `toml:"strict"`
	MaxPasses   int  `toml:"max_passes"`
}

type ToolchainConfig struct {
	Mode           ToolchainMode `toml:"mode"`
	TinyTeXVersion string        `toml:"tinytex_version"`
	Repository     string        `toml:"repository"`
}

type FontsConfig struct {
	Dirs []string `toml:"dirs"`
}

type PackagesConfig struct {
	Extra []string `toml:"extra"`
}

type WatchConfig struct {
	DebounceMs int      `toml:"debounce_ms"`
	Ignore     []string `toml:"ignore"`
}

// DefaultProjectConfig returns a ProjectConfig populated with SPEC.md defaults.
func DefaultProjectConfig() ProjectConfig {
	return ProjectConfig{
		Schema: CurrentSchema,
		Project: ProjectSection{
			OutputDir: ".",
		},
		Build: BuildSection{
			SyncTeX:   true,
			MaxPasses: 6,
		},
		Toolchain: ToolchainConfig{
			Mode:           ToolchainManaged,
			TinyTeXVersion: DefaultTinyTeXVersion,
		},
		Watch: WatchConfig{
			DebounceMs: 150,
		},
	}
}

// Validate checks ProjectConfig invariants against SPEC.md §4.4 and §3.4.
func (c ProjectConfig) Validate() error {
	if c.Schema != CurrentSchema {
		return fmt.Errorf("%w: unsupported schema version %d (expected %d)", ErrInvalidConfig, c.Schema, CurrentSchema)
	}
	if c.Build.MaxPasses < MinPasses || c.Build.MaxPasses > MaxPasses {
		return fmt.Errorf("%w: build.max_passes=%d must be between %d and %d", ErrInvalidConfig, c.Build.MaxPasses, MinPasses, MaxPasses)
	}
	switch c.Toolchain.Mode {
	case ToolchainManaged, ToolchainAuto, ToolchainSystem:
	default:
		return fmt.Errorf("%w: toolchain.mode=%q must be one of managed, auto, system", ErrInvalidConfig, c.Toolchain.Mode)
	}
	if c.Watch.DebounceMs < 0 {
		return fmt.Errorf("%w: watch.debounce_ms=%d must be >= 0", ErrInvalidConfig, c.Watch.DebounceMs)
	}
	return nil
}

// Lockfile represents the machine-generated recto.lock schema.
type Lockfile struct {
	Schema         int             `toml:"schema"`
	TinyTeXVersion string          `toml:"tinytex_version"`
	TeXLiveYear    int             `toml:"texlive_year"`
	Repository     string          `toml:"repository"`
	Packages       []LockedPackage `toml:"package"`
}

// LockedPackage records a pinned TeX Live package in recto.lock.
type LockedPackage struct {
	Name     string `toml:"name"`
	Revision int    `toml:"revision"`
	Reason   string `toml:"reason"`
	Font     bool   `toml:"font"`
}

// DefaultLockfile returns an initialized Lockfile with default metadata.
func DefaultLockfile() Lockfile {
	return Lockfile{
		Schema:         CurrentSchema,
		TinyTeXVersion: DefaultTinyTeXVersion,
		TeXLiveYear:    DefaultTeXLiveYear,
		Repository:     DefaultRepository,
	}
}

// Validate checks Lockfile schema and package entry invariants.
func (l Lockfile) Validate() error {
	if l.Schema != CurrentSchema {
		return fmt.Errorf("%w: unsupported lockfile schema version %d (expected %d)", ErrInvalidConfig, l.Schema, CurrentSchema)
	}
	for i, pkg := range l.Packages {
		if strings.TrimSpace(pkg.Name) == "" {
			return fmt.Errorf("%w: lockfile package[%d] has empty name", ErrInvalidConfig, i)
		}
	}
	return nil
}
