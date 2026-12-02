package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Rhythm2310/recto-tex/pkg/manifest"
	"github.com/Rhythm2310/recto-tex/pkg/texlog"
)

var trackedAuxExtensions = map[string]bool{
	".aux": true, ".toc": true, ".lof": true, ".lot": true, ".out": true,
	".bbl": true, ".bcf": true, ".idx": true, ".ind": true, ".glo": true,
	".gls": true, ".acn": true, ".acr": true, ".nav": true, ".snm": true,
	".vrb": true, ".lol": true,
}

var forwardRefMarkers = []string{
	`\newlabel`,
	`\contentsline`,
	`\citation`,
	`\bibdata`,
	`\bibcite`,
	`\abx@aux@cite`,
	`\@writefile`,
	`\BOOKMARK`,
	`<bcf:citekey`,
	`<bcf:bibdata`,
}

// StateSnapshot captures the per-file and composite SHA-256 hashes for a pass.
type StateSnapshot struct {
	Pass       int
	Digest     string
	FileHashes map[string]string
	HasFwdRefs bool
}

// Evaluation reports convergence status after pass k.
type Evaluation struct {
	Converged    bool
	Digest       string
	ChangedFiles []string
}

// Tracker evaluates multi-pass auxiliary convergence and detects cycles (E0402)
// or pass-limit exhaustion (E0401).
type Tracker struct {
	maxPasses   int
	seenDigests map[string]int
	prev        *StateSnapshot
}

// NewTracker creates a Tracker bounded by maxPasses (clamped to 1..15).
func NewTracker(maxPasses int) *Tracker {
	if maxPasses < manifest.MinPasses {
		maxPasses = manifest.MinPasses
	}
	if maxPasses > manifest.MaxPasses {
		maxPasses = manifest.MaxPasses
	}
	return &Tracker{
		maxPasses:   maxPasses,
		seenDigests: make(map[string]int),
	}
}

// Evaluate captures the auxiliary state snapshot after pass and determines
// whether compilation has converged, needs another pass, or hit a cycle/cap.
func (t *Tracker) Evaluate(pass int, cacheDir, jobname string, parseRes texlog.ParseResult, auxToolRan bool) (Evaluation, error) {
	snap, err := CaptureSnapshot(pass, cacheDir, jobname)
	if err != nil {
		return Evaluation{}, err
	}

	var changed []string
	if t.prev != nil {
		changed = diffFileMaps(t.prev.FileHashes, snap.FileHashes)
	}

	rerunRequested := auxToolRan || len(parseRes.RerunHints) > 0

	// Fixed-point convergence check.
	if !rerunRequested {
		if pass >= 2 && t.prev != nil && snap.Digest == t.prev.Digest {
			t.prev = &snap
			return Evaluation{Converged: true, Digest: snap.Digest}, nil
		}
		if pass == 1 && !snap.HasFwdRefs {
			t.prev = &snap
			return Evaluation{Converged: true, Digest: snap.Digest}, nil
		}
	}

	// Oscillation cycle detection: H_k == H_j where j < k-1 (e.g., pass 3 == pass 1).
	if prevPass, seen := t.seenDigests[snap.Digest]; seen && prevPass < pass-1 && !auxToolRan {
		oscFiles := changed
		if len(oscFiles) == 0 {
			oscFiles = sortedMapKeys(snap.FileHashes)
		}
		return Evaluation{Digest: snap.Digest, ChangedFiles: oscFiles},
			fmt.Errorf("%w: pass %d matched pass %d (oscillating files: %s); check varioref page boundaries, unstable longtable widths, or non-deterministic Lua output",
				manifest.ErrOscillation, pass, prevPass, strings.Join(oscFiles, ", "))
	}

	t.seenDigests[snap.Digest] = pass
	t.prev = &snap

	if pass >= t.maxPasses {
		if len(changed) == 0 {
			changed = sortedMapKeys(snap.FileHashes)
		}
		return Evaluation{Digest: snap.Digest, ChangedFiles: changed},
			fmt.Errorf("%w: did not converge after %d passes (mutating files: %s)",
				manifest.ErrNonConvergence, t.maxPasses, strings.Join(changed, ", "))
	}

	return Evaluation{
		Converged:    false,
		Digest:       snap.Digest,
		ChangedFiles: changed,
	}, nil
}

// CaptureSnapshot discovers tracked auxiliary files from .fls and cacheDir,
// hashes each deterministically, and returns the composite pass snapshot.
func CaptureSnapshot(pass int, cacheDir, jobname string) (StateSnapshot, error) {
	absCache, err := filepath.Abs(cacheDir)
	if err != nil {
		return StateSnapshot{}, fmt.Errorf("engine: resolve cache dir %s: %w", cacheDir, err)
	}

	tracked := make(map[string]string) // normalized rel key -> abs path
	addCandidate := func(absPath string) {
		clean := filepath.Clean(absPath)
		ext := strings.ToLower(filepath.Ext(clean))
		if !trackedAuxExtensions[ext] {
			return
		}
		if !isPathInside(absCache, clean) {
			return
		}
		// #nosec G703 -- clean is verified inside absCache by isPathInside.
		info, statErr := os.Stat(clean)
		if statErr != nil || info.IsDir() {
			return
		}
		rel, relErr := filepath.Rel(absCache, clean)
		if relErr != nil || strings.HasPrefix(rel, "..") {
			return
		}
		tracked[filepath.ToSlash(rel)] = clean
	}

	flsPath := filepath.Join(absCache, jobname+".fls")
	// #nosec G304 -- flsPath is inside isolated CacheDir.
	if flsData, readErr := os.ReadFile(filepath.Clean(flsPath)); readErr == nil {
		for _, line := range strings.Split(strings.ReplaceAll(string(flsData), "\r\n", "\n"), "\n") {
			if !strings.HasPrefix(line, "OUTPUT ") {
				continue
			}
			outPath := strings.TrimSpace(strings.TrimPrefix(line, "OUTPUT "))
			if outPath == "" {
				continue
			}
			if !filepath.IsAbs(outPath) {
				outPath = filepath.Join(absCache, outPath)
			}
			addCandidate(outPath)
		}
	}

	// Explicitly include <jobname>.aux and sub-.aux files from \include.
	addCandidate(filepath.Join(absCache, jobname+".aux"))
	_ = filepath.WalkDir(absCache, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		if strings.EqualFold(filepath.Ext(d.Name()), ".aux") {
			addCandidate(p)
		}
		return nil
	})

	keys := make([]string, 0, len(tracked))
	for k := range tracked {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	fileHashes := make(map[string]string, len(keys))
	composite := sha256.New()
	hasFwdRefs := false

	for _, relKey := range keys {
		absPath := tracked[relKey]
		// #nosec G304 -- absPath is verified inside isolated CacheDir.
		raw, readErr := os.ReadFile(filepath.Clean(absPath))
		if readErr != nil {
			continue
		}
		sum := sha256.Sum256(raw)
		hexSum := hex.EncodeToString(sum[:])
		fileHashes[relKey] = hexSum
		_, _ = fmt.Fprintf(composite, "%s:%s\n", relKey, hexSum)

		if !hasFwdRefs {
			hasFwdRefs = fileRequiresMultiPass(relKey, raw)
		}
	}

	return StateSnapshot{
		Pass:       pass,
		Digest:     hex.EncodeToString(composite.Sum(nil)),
		FileHashes: fileHashes,
		HasFwdRefs: hasFwdRefs,
	}, nil
}

func fileRequiresMultiPass(relKey string, raw []byte) bool {
	ext := strings.ToLower(filepath.Ext(relKey))
	if ext != ".aux" && len(raw) > 0 {
		return true
	}
	text := string(raw)
	for _, marker := range forwardRefMarkers {
		if strings.Contains(text, marker) {
			return true
		}
	}
	return false
}

func diffFileMaps(a, b map[string]string) []string {
	seen := make(map[string]bool, len(a)+len(b))
	var changed []string
	for k, va := range a {
		seen[k] = true
		if vb, ok := b[k]; !ok || va != vb {
			changed = append(changed, k)
		}
	}
	for k := range b {
		if !seen[k] {
			changed = append(changed, k)
		}
	}
	sort.Strings(changed)
	return changed
}

func sortedMapKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
