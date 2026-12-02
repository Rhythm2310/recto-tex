package engine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Rhythm2310/recto-tex/internal/bootstrap"
	"github.com/Rhythm2310/recto-tex/internal/proc"
	"github.com/Rhythm2310/recto-tex/pkg/manifest"
	"github.com/Rhythm2310/recto-tex/pkg/texlog"
)

// RunIndexIfNeeded executes makeindex when <jobname>.idx exists, is non-empty,
// and differs from the previously processed .idx digest.
func RunIndexIfNeeded(
	ctx context.Context,
	runner proc.Runner,
	ws Workspace,
	tc bootstrap.Toolchain,
	state *AuxToolState,
) (ran bool, diags []texlog.Diagnostic, err error) {
	if state == nil {
		state = &AuxToolState{}
	}

	idxPath := filepath.Join(ws.CacheDir, ws.Jobname+".idx")
	if !nonEmptyFileExists(idxPath) {
		return false, nil, nil
	}

	// #nosec G304 -- idxPath is inside isolated CacheDir.
	idxBytes, readErr := os.ReadFile(filepath.Clean(idxPath))
	if readErr != nil {
		return false, nil, fmt.Errorf("engine: read index input %s: %w", idxPath, readErr)
	}
	sum := sha256.Sum256(idxBytes)
	digest := hex.EncodeToString(sum[:])
	if digest == state.LastMakeIndexDigest {
		return false, nil, nil
	}

	binPath, err := resolveAuxBinary(ctx, tc, nil, "makeindex", "makeindex.exe")
	if err != nil {
		return false, nil, err
	}

	var out bytes.Buffer
	res, runErr := runner.Run(ctx, proc.Spec{
		Path:   binPath,
		Args:   []string{ws.Jobname + ".idx"},
		Dir:    ws.CacheDir,
		Env:    buildIsolatedTeXEnv(nil, ws, tc, nil),
		Stdout: &out,
		Stderr: &out,
	})
	if runErr != nil {
		return true, nil, runErr
	}
	if res.ExitCode != 0 {
		ilgPath := filepath.Join(ws.CacheDir, ws.Jobname+".ilg")
		diags := parseAuxToolLog(ilgPath, "E0412", "makeindex failed", out.String())
		return true, diags, fmt.Errorf("%w: makeindex exited with code %d", manifest.ErrCompilationFailed, res.ExitCode)
	}

	state.LastMakeIndexDigest = digest
	return true, nil, nil
}

func nonEmptyFileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir() && info.Size() > 0
}
