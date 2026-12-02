package engine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Rhythm2310/recto-tex/internal/bootstrap"
	"github.com/Rhythm2310/recto-tex/internal/proc"
	"github.com/Rhythm2310/recto-tex/pkg/manifest"
	"github.com/Rhythm2310/recto-tex/pkg/texlog"
)

// AuxToolState tracks input digests across passes so auxiliary tools never
// re-run needlessly when their inputs are unchanged.
type AuxToolState struct {
	LastBiberDigest     string
	LastBibTeXDigest    string
	LastMakeIndexDigest string
}

// MissingBinaryError signals that an external TeX tool binary (such as biber
// or makeindex) was not found in the active toolchain.
type MissingBinaryError struct {
	Binary string
}

func (e *MissingBinaryError) Error() string {
	return fmt.Sprintf("missing auxiliary tool %q", e.Binary)
}

func (e *MissingBinaryError) Unwrap() error {
	return manifest.ErrBootstrap
}

// BinaryEnsureHook allows callers (such as Epic 5's auto-resolver) to install
// a missing tool binary like biber or makeindex on demand.
type BinaryEnsureHook func(ctx context.Context, binary string) error

// RunBibToolIfNeeded detects whether biber (.bcf) or bibtex (.aux) should run,
// checks its content-addressable change guard, executes it, and translates .blg
// failures into E0410 / E0411 diagnostics.
func RunBibToolIfNeeded(
	ctx context.Context,
	runner proc.Runner,
	ws Workspace,
	tc bootstrap.Toolchain,
	state *AuxToolState,
	ensureBinary BinaryEnsureHook,
) (ran bool, diags []texlog.Diagnostic, err error) {
	if state == nil {
		state = &AuxToolState{}
	}

	bcfPath := filepath.Join(ws.CacheDir, ws.Jobname+".bcf")
	// #nosec G304 -- bcfPath is inside isolated CacheDir.
	if bcfBytes, readErr := os.ReadFile(filepath.Clean(bcfPath)); readErr == nil {
		bcfText := string(bcfBytes)
		if strings.Contains(bcfText, "<bcf:citekey") || strings.Contains(bcfText, "<bcf:bibdata") {
			return runBiber(ctx, runner, ws, tc, state, bcfBytes, ensureBinary)
		}
	}

	return runBibTeXIfNeeded(ctx, runner, ws, tc, state, ensureBinary)
}

func runBiber(
	ctx context.Context,
	runner proc.Runner,
	ws Workspace,
	tc bootstrap.Toolchain,
	state *AuxToolState,
	bcfBytes []byte,
	ensureBinary BinaryEnsureHook,
) (bool, []texlog.Diagnostic, error) {
	bibFiles := extractBiberDatasources(string(bcfBytes))
	digest := computeBibInputDigest(bcfBytes, ws.ProjectRoot, bibFiles)
	if digest == state.LastBiberDigest {
		return false, nil, nil
	}

	binPath, err := resolveAuxBinary(ctx, tc, ensureBinary, "biber", "biber.exe")
	if err != nil {
		return false, nil, err
	}

	var out bytes.Buffer
	res, runErr := runner.Run(ctx, proc.Spec{
		Path:   binPath,
		Args:   []string{"--input-directory=" + ws.ProjectRoot, "--output-directory=" + ws.CacheDir, ws.Jobname},
		Dir:    ws.ProjectRoot,
		Env:    buildIsolatedTeXEnv(nil, ws, tc, nil),
		Stdout: &out,
		Stderr: &out,
	})
	if runErr != nil {
		return true, nil, runErr
	}
	if res.ExitCode != 0 {
		blgPath := filepath.Join(ws.CacheDir, ws.Jobname+".blg")
		diags := parseAuxToolLog(blgPath, "E0410", "biber failed", out.String())
		return true, diags, fmt.Errorf("%w: biber exited with code %d", manifest.ErrCompilationFailed, res.ExitCode)
	}

	state.LastBiberDigest = digest
	return true, nil, nil
}

func runBibTeXIfNeeded(
	ctx context.Context,
	runner proc.Runner,
	ws Workspace,
	tc bootstrap.Toolchain,
	state *AuxToolState,
	ensureBinary BinaryEnsureHook,
) (bool, []texlog.Diagnostic, error) {
	auxLines, bibNames, hasBibData, hasCiteOrStyle := collectBibTeXAuxSignals(ws.CacheDir)
	if !hasBibData || !hasCiteOrStyle {
		return false, nil, nil
	}

	digest := computeBibInputDigest([]byte(strings.Join(auxLines, "\n")), ws.ProjectRoot, bibNames)
	if digest == state.LastBibTeXDigest {
		return false, nil, nil
	}

	binPath, err := resolveAuxBinary(ctx, tc, ensureBinary, "bibtex", "bibtex.exe")
	if err != nil {
		return false, nil, err
	}

	var out bytes.Buffer
	res, runErr := runner.Run(ctx, proc.Spec{
		Path:   binPath,
		Args:   []string{ws.Jobname},
		Dir:    ws.CacheDir,
		Env:    buildIsolatedTeXEnv(nil, ws, tc, nil),
		Stdout: &out,
		Stderr: &out,
	})
	if runErr != nil {
		return true, nil, runErr
	}
	if res.ExitCode != 0 {
		blgPath := filepath.Join(ws.CacheDir, ws.Jobname+".blg")
		diags := parseAuxToolLog(blgPath, "E0411", "bibtex failed", out.String())
		return true, diags, fmt.Errorf("%w: bibtex exited with code %d", manifest.ErrCompilationFailed, res.ExitCode)
	}

	state.LastBibTeXDigest = digest
	return true, nil, nil
}

func collectBibTeXAuxSignals(cacheDir string) (sigLines []string, bibFiles []string, hasBibData, hasCiteOrStyle bool) {
	var auxPaths []string
	_ = filepath.WalkDir(cacheDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if strings.EqualFold(filepath.Ext(d.Name()), ".aux") {
			auxPaths = append(auxPaths, p)
		}
		return nil
	})
	sort.Strings(auxPaths)

	seenBib := make(map[string]bool)
	for _, auxPath := range auxPaths {
		// #nosec G304 -- auxPath is inside isolated CacheDir.
		raw, err := os.ReadFile(filepath.Clean(auxPath))
		if err != nil {
			continue
		}
		for _, line := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
			trimmed := strings.TrimSpace(line)
			switch {
			case strings.HasPrefix(trimmed, `\bibdata{`):
				hasBibData = true
				sigLines = append(sigLines, trimmed)
				inner := strings.TrimSuffix(strings.TrimPrefix(trimmed, `\bibdata{`), `}`)
				for _, part := range strings.Split(inner, ",") {
					name := strings.TrimSpace(part)
					if name == "" {
						continue
					}
					if !strings.HasSuffix(strings.ToLower(name), ".bib") {
						name += ".bib"
					}
					if !seenBib[name] {
						seenBib[name] = true
						bibFiles = append(bibFiles, name)
					}
				}
			case strings.HasPrefix(trimmed, `\citation{`), strings.HasPrefix(trimmed, `\bibstyle{`):
				hasCiteOrStyle = true
				sigLines = append(sigLines, trimmed)
			}
		}
	}
	sort.Strings(bibFiles)
	return sigLines, bibFiles, hasBibData, hasCiteOrStyle
}

func extractBiberDatasources(bcf string) []string {
	var out []string
	seen := make(map[string]bool)
	rest := bcf
	const openTag = "<bcf:datasource"
	const closeTag = "</bcf:datasource>"
	for {
		i := strings.Index(rest, openTag)
		if i < 0 {
			break
		}
		rest = rest[i:]
		gt := strings.IndexByte(rest, '>')
		if gt < 0 {
			break
		}
		end := strings.Index(rest[gt+1:], closeTag)
		if end < 0 {
			break
		}
		val := strings.TrimSpace(rest[gt+1 : gt+1+end])
		if val != "" && !seen[val] {
			seen[val] = true
			out = append(out, val)
		}
		rest = rest[gt+1+end+len(closeTag):]
	}
	sort.Strings(out)
	return out
}

func computeBibInputDigest(primary []byte, projectRoot string, bibFiles []string) string {
	h := sha256.New()
	_, _ = h.Write(primary)
	_, _ = h.Write([]byte{'\n'})
	for _, rel := range bibFiles {
		p := rel
		if !filepath.IsAbs(p) {
			p = filepath.Join(projectRoot, filepath.FromSlash(rel))
		}
		// #nosec G304 -- p is a project-referenced .bib file.
		data, err := os.ReadFile(filepath.Clean(p))
		if err == nil {
			sum := sha256.Sum256(data)
			_, _ = fmt.Fprintf(h, "%s:%x\n", rel, sum)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

func resolveAuxBinary(ctx context.Context, tc bootstrap.Toolchain, ensureBinary BinaryEnsureHook, names ...string) (string, error) {
	if p, ok := findAuxBinary(tc, names...); ok {
		return p, nil
	}
	if ensureBinary != nil {
		if err := ensureBinary(ctx, names[0]); err != nil {
			return "", err
		}
		if p, ok := findAuxBinary(tc, names...); ok {
			return p, nil
		}
	}
	return "", &MissingBinaryError{Binary: names[0]}
}

func findAuxBinary(tc bootstrap.Toolchain, names ...string) (string, bool) {
	if tc.BinDir != "" {
		for _, name := range names {
			p := filepath.Join(tc.BinDir, name)
			if info, err := os.Stat(p); err == nil && !info.IsDir() {
				return p, true
			}
		}
	}
	if tc.Kind == "system" || tc.BinDir == "" {
		for _, name := range names {
			if p, err := exec.LookPath(name); err == nil {
				return p, true
			}
		}
	}
	return "", false
}

func parseAuxToolLog(logPath, code, title, stdoutFallback string) []texlog.Diagnostic {
	var body string
	// #nosec G304 -- logPath is .blg or .ilg inside isolated CacheDir.
	if raw, err := os.ReadFile(filepath.Clean(logPath)); err == nil {
		body = string(raw)
	} else {
		body = stdoutFallback
	}

	var errs []string
	for _, line := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.Contains(trimmed, "ERROR") ||
			strings.Contains(trimmed, "I found no") ||
			strings.Contains(trimmed, "I couldn't") ||
			strings.Contains(trimmed, "Repeated entry") ||
			strings.Contains(trimmed, "error") {
			errs = append(errs, trimmed)
		}
	}
	msg := strings.TrimSpace(stdoutFallback)
	if len(errs) > 0 {
		msg = strings.Join(errs, "\n")
	} else if msg == "" {
		msg = strings.TrimSpace(body)
	}
	if msg == "" {
		msg = title
	}
	return []texlog.Diagnostic{
		{
			Code:     code,
			Severity: texlog.SeverityError,
			Title:    title,
			Message:  msg,
			Note:     msg,
			Span:     texlog.Span{File: filepath.Base(logPath)},
		},
	}
}
