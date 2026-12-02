package engine

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/Rhythm2310/recto-tex/internal/bootstrap"
	"github.com/Rhythm2310/recto-tex/internal/diagnostics"
	"github.com/Rhythm2310/recto-tex/internal/proc"
	"github.com/Rhythm2310/recto-tex/pkg/manifest"
	"github.com/Rhythm2310/recto-tex/pkg/texlog"
)

const maxResolveAttempts = 20

// ResourceResolver connects Epic 5's auto-package/font/binary resolver to the
// multi-pass compilation loop.
type ResourceResolver interface {
	SyncLockfile(ctx context.Context, tc bootstrap.Toolchain) ([]string, error)
	ResolveMissing(ctx context.Context, tc bootstrap.Toolchain, missing []texlog.MissingResource) (installed []string, retry bool, err error)
	EnsureBinary(ctx context.Context, tc bootstrap.Toolchain, binary string) error
}

// BuildOptions configures a complete multi-pass LuaLaTeX build.
type BuildOptions struct {
	ProjectRoot      string
	EntryTex         string
	OutputDir        string
	Output           string
	Jobname          string
	Toolchain        bootstrap.Toolchain
	Runner           proc.Runner
	Resolver         ResourceResolver
	SyncTeX          bool
	KeepLogs         bool
	ShellEscape      bool
	Strict           bool
	Verbose          bool
	Quiet            bool
	Offline          bool
	Frozen           bool
	MaxPasses        int
	FontDirs         []string
	CacheDirOverride string
	FallbackCacheDir string
	OnStatus         func(string)
	VerboseWriter    io.Writer
	Getenv           func(string) string
}

// BuildResult summarizes the outcome, metrics, and diagnostics of a build.
type BuildResult struct {
	Workspace         Workspace
	Artifacts         PromotedArtifacts
	ParseResult       texlog.ParseResult
	Filtered          diagnostics.FilteredResult
	Passes            int
	PageCount         int
	Duration          time.Duration
	InstalledPackages []string
}

// Build executes the isolated multi-pass LuaLaTeX compilation pipeline.
func Build(ctx context.Context, opts BuildOptions) (BuildResult, error) {
	start := time.Now()
	result := BuildResult{}

	ws, err := PrepareWorkspace(WorkspaceOptions{
		ProjectRoot:      opts.ProjectRoot,
		EntryTex:         opts.EntryTex,
		OutputDir:        opts.OutputDir,
		Output:           opts.Output,
		Jobname:          opts.Jobname,
		CacheDirOverride: opts.CacheDirOverride,
		FallbackCacheDir: opts.FallbackCacheDir,
		Getenv:           opts.Getenv,
	})
	if err != nil {
		return result, err
	}
	result.Workspace = ws

	runner := opts.Runner
	if runner == nil {
		runner = proc.NewOSRunner()
	}

	maxPasses := opts.MaxPasses
	if maxPasses <= 0 {
		maxPasses = 6
	}

	if opts.Resolver != nil {
		notifyStatus(opts.OnStatus, "syncing locked packages")
		synced, syncErr := opts.Resolver.SyncLockfile(ctx, opts.Toolchain)
		if syncErr != nil {
			result.Duration = time.Since(start)
			result.Filtered.Errors = append(result.Filtered.Errors, diagnostics.FromError(syncErr))
			return result, syncErr
		}
		result.InstalledPackages = append(result.InstalledPackages, synced...)
	}

	var ensureBinaryHook BinaryEnsureHook
	if opts.Resolver != nil {
		ensureBinaryHook = func(c context.Context, binary string) error {
			return opts.Resolver.EnsureBinary(c, opts.Toolchain, binary)
		}
	}

	tracker := NewTracker(maxPasses)
	auxState := &AuxToolState{}
	resolveAttempts := 0
	pass := 1

	for {
		if err := ctx.Err(); err != nil {
			result.Duration = time.Since(start)
			return result, err
		}

		notifyStatus(opts.OnStatus, fmt.Sprintf("pass %d/%d · compiling %s", pass, maxPasses, ws.Jobname))

		var stdoutBuf, stderrBuf bytes.Buffer
		spec := BuildLuaLaTeXSpec(RunRequest{
			Workspace:   ws,
			Toolchain:   opts.Toolchain,
			SyncTeX:     opts.SyncTeX,
			ShellEscape: opts.ShellEscape,
			FontDirs:    opts.FontDirs,
			Stdout:      &stdoutBuf,
			Stderr:      &stderrBuf,
		})
		if opts.Verbose && opts.VerboseWriter != nil {
			_, _ = fmt.Fprintf(opts.VerboseWriter, "[pass %d] %s %v\n", pass, spec.Path, spec.Args)
		}

		runRes, runErr := runner.Run(ctx, spec)
		if runErr != nil {
			result.Duration = time.Since(start)
			return result, runErr
		}

		parseRes, parseErr := readAndParseLaTeXLog(ws, stdoutBuf.Bytes(), stderrBuf.Bytes())
		if parseErr != nil {
			result.Duration = time.Since(start)
			return result, parseErr
		}
		result.ParseResult = parseRes
		result.Passes = pass
		if parseRes.PageCount > 0 {
			result.PageCount = parseRes.PageCount
		}

		if parseRes.Fatal || runRes.ExitCode != 0 {
			if opts.Resolver != nil && len(parseRes.Missing) > 0 && resolveAttempts < maxResolveAttempts {
				notifyStatus(opts.OnStatus, fmt.Sprintf("pass %d/%d · resolving missing dependencies", pass, maxPasses))
				installed, retry, resErr := opts.Resolver.ResolveMissing(ctx, opts.Toolchain, parseRes.Missing)
				result.InstalledPackages = append(result.InstalledPackages, installed...)
				if resErr != nil {
					result.Duration = time.Since(start)
					result.Filtered = diagnostics.Filter(parseRes, filterOptsFromBuild(opts))
					result.Filtered.Errors = append(result.Filtered.Errors, diagnostics.FromError(resErr))
					return result, resErr
				}
				if retry {
					resolveAttempts++
					continue // Retry same pass number per SPEC.md §3.4.
				}
			}

			result.Duration = time.Since(start)
			result.Filtered = diagnostics.Filter(parseRes, filterOptsFromBuild(opts))
			if len(result.Filtered.Errors) == 0 {
				result.Filtered.Errors = append(result.Filtered.Errors, texlog.Diagnostic{
					Code:     "E0100",
					Severity: texlog.SeverityError,
					Title:    fmt.Sprintf("lualatex exited with status %d", runRes.ExitCode),
					Message:  firstNonEmpty(stderrBuf.String(), stdoutBuf.String(), "compilation failed"),
				})
			}
			return result, fmt.Errorf("%w: lualatex exited with code %d", manifest.ErrCompilationFailed, runRes.ExitCode)
		}

		bibRan, bibDiags, bibErr := RunBibToolIfNeeded(ctx, runner, ws, opts.Toolchain, auxState, ensureBinaryHook)
		if bibRan {
			notifyStatus(opts.OnStatus, fmt.Sprintf("pass %d/%d · ran bibliography tool", pass, maxPasses))
		}
		if bibErr != nil {
			result.Duration = time.Since(start)
			result.ParseResult.Diagnostics = append(result.ParseResult.Diagnostics, bibDiags...)
			result.Filtered = diagnostics.Filter(result.ParseResult, filterOptsFromBuild(opts))
			if len(bibDiags) == 0 {
				result.Filtered.Errors = append(result.Filtered.Errors, diagnostics.FromError(bibErr))
			}
			return result, bibErr
		}

		idxRan, idxDiags, idxErr := RunIndexIfNeeded(ctx, runner, ws, opts.Toolchain, auxState)
		if idxRan {
			notifyStatus(opts.OnStatus, fmt.Sprintf("pass %d/%d · ran makeindex", pass, maxPasses))
		}
		if idxErr != nil {
			result.Duration = time.Since(start)
			result.ParseResult.Diagnostics = append(result.ParseResult.Diagnostics, idxDiags...)
			result.Filtered = diagnostics.Filter(result.ParseResult, filterOptsFromBuild(opts))
			if len(idxDiags) == 0 {
				result.Filtered.Errors = append(result.Filtered.Errors, diagnostics.FromError(idxErr))
			}
			return result, idxErr
		}

		auxToolRan := bibRan || idxRan
		eval, evalErr := tracker.Evaluate(pass, ws.CacheDir, ws.Jobname, parseRes, auxToolRan)
		if opts.Verbose && opts.VerboseWriter != nil {
			_, _ = fmt.Fprintf(opts.VerboseWriter, "[pass %d] digest=%s converged=%v changed=%v\n", pass, eval.Digest, eval.Converged, eval.ChangedFiles)
		}
		if evalErr != nil {
			result.Duration = time.Since(start)
			result.Filtered = diagnostics.Filter(parseRes, filterOptsFromBuild(opts))
			result.Filtered.Errors = append(result.Filtered.Errors, diagnostics.FromError(evalErr))
			return result, evalErr
		}
		if eval.Converged {
			break
		}
		pass++
	}

	result.Filtered = diagnostics.Filter(result.ParseResult, filterOptsFromBuild(opts))
	if opts.Strict && result.Filtered.StrictFailed {
		result.Duration = time.Since(start)
		return result, manifest.ErrStrictWarnings
	}

	promoted, err := PromoteArtifacts(ws, PromoteOptions{
		SyncTeX:  opts.SyncTeX,
		KeepLogs: opts.KeepLogs,
	})
	if err != nil {
		result.Duration = time.Since(start)
		return result, err
	}
	result.Artifacts = promoted
	result.Duration = time.Since(start)
	return result, nil
}

func readAndParseLaTeXLog(ws Workspace, stdoutFallback, stderrFallback []byte) (texlog.ParseResult, error) {
	logPath := filepath.Join(ws.CacheDir, ws.Jobname+".log")
	// #nosec G304 -- logPath is inside isolated CacheDir.
	if raw, err := os.ReadFile(filepath.Clean(logPath)); err == nil {
		return texlog.ParseBytes(raw)
	}
	combined := append([]byte(nil), stdoutFallback...)
	combined = append(combined, stderrFallback...)
	return texlog.ParseBytes(combined)
}

func filterOptsFromBuild(opts BuildOptions) diagnostics.FilterOptions {
	return diagnostics.FilterOptions{
		Strict:  opts.Strict,
		Verbose: opts.Verbose,
		Quiet:   opts.Quiet,
	}
}

func notifyStatus(fn func(string), msg string) {
	if fn != nil {
		fn(msg)
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
