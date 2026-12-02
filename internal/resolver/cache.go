// Package resolver implements Tectonic-style 3-tier missing TeX package,
// font, and tool resolution, font index refreshes, and recto.lock syncing.
package resolver

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Rhythm2310/recto-tex/pkg/texlog"
)

const SearchCacheTTL = 14 * 24 * time.Hour

//go:embed builtin_map.json
var rawBuiltinMap []byte

// Resolution identifies a resolved TeX Live package and whether it is a font package.
type Resolution struct {
	Package string `json:"package"`
	Font    bool   `json:"font"`
}

type builtinSchema struct {
	Files    map[string]string `json:"files"`
	Fonts    map[string]string `json:"fonts"`
	Binaries map[string]string `json:"binaries"`
}

var (
	builtinFiles      map[string]string
	builtinFilesLower map[string]string
	builtinFontsNorm  map[string]string
	builtinBinaries   map[string]string
	builtinTotalCount int
)

func init() {
	var parsed builtinSchema
	if err := json.Unmarshal(rawBuiltinMap, &parsed); err != nil {
		panic(fmt.Sprintf("resolver: parse embedded builtin_map.json: %v", err))
	}
	builtinFiles = parsed.Files
	builtinFilesLower = make(map[string]string, len(parsed.Files))
	for k, v := range parsed.Files {
		builtinFilesLower[strings.ToLower(k)] = v
	}
	builtinFontsNorm = make(map[string]string, len(parsed.Fonts))
	for k, v := range parsed.Fonts {
		builtinFontsNorm[normalizeFontKey(k)] = v
	}
	builtinBinaries = parsed.Binaries
	builtinTotalCount = len(parsed.Files) + len(parsed.Fonts) + len(parsed.Binaries)
}

// BuiltinCount returns the total number of curated entries in builtin_map.json.
func BuiltinCount() int {
	return builtinTotalCount
}

// LookupBuiltin performs a Tier 1 fast-path lookup in the embedded map.
func LookupBuiltin(kind texlog.MissingKind, target string) (Resolution, bool) {
	trimmed := strings.TrimSpace(target)
	if trimmed == "" {
		return Resolution{}, false
	}
	switch kind {
	case texlog.MissingFont:
		if pkg, ok := builtinFontsNorm[normalizeFontKey(trimmed)]; ok {
			return Resolution{Package: pkg, Font: true}, true
		}
	case texlog.MissingBinary:
		if pkg, ok := builtinBinaries[strings.ToLower(trimmed)]; ok {
			return Resolution{Package: pkg, Font: false}, true
		}
	default:
		base := filepath.Base(trimmed)
		if pkg, ok := builtinFiles[base]; ok {
			return Resolution{Package: pkg, Font: false}, true
		}
		if pkg, ok := builtinFilesLower[strings.ToLower(base)]; ok {
			return Resolution{Package: pkg, Font: false}, true
		}
	}
	return Resolution{}, false
}

func normalizeFontKey(name string) string {
	lower := strings.ToLower(strings.TrimSpace(name))
	lower = strings.TrimSuffix(lower, ".otf")
	lower = strings.TrimSuffix(lower, ".ttf")
	var b strings.Builder
	for _, r := range lower {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

type cacheEntry struct {
	Package    string    `json:"package"`
	ResolvedAt time.Time `json:"resolved_at"`
	IsFont     bool      `json:"is_font"`
}

// SearchCache persists Tier 2 target -> package resolutions at pkg-index.json
// with a 14-day TTL.
type SearchCache struct {
	path    string
	now     func() time.Time
	entries map[string]cacheEntry
}

// NewSearchCache creates a SearchCache backed by path.
func NewSearchCache(path string, nowFn func() time.Time) *SearchCache {
	if nowFn == nil {
		nowFn = time.Now
	}
	return &SearchCache{
		path:    path,
		now:     nowFn,
		entries: make(map[string]cacheEntry),
	}
}

// Load reads cache entries from disk, pruning expired entries and recovering
// cleanly if the cache file is missing or malformed.
func (c *SearchCache) Load() error {
	c.entries = make(map[string]cacheEntry)
	if c.path == "" {
		return nil
	}
	// #nosec G304 -- c.path is DataDir/cache/pkg-index.json.
	raw, err := os.ReadFile(filepath.Clean(c.path))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("resolver: read search cache %s: %w", c.path, err)
	}
	var disk map[string]cacheEntry
	if json.Unmarshal(raw, &disk) == nil {
		cutoff := c.now().Add(-SearchCacheTTL)
		for k, v := range disk {
			if v.ResolvedAt.After(cutoff) && v.Package != "" {
				c.entries[k] = v
			}
		}
	}
	return nil
}

// Get returns a non-expired cached resolution for key.
func (c *SearchCache) Get(key string) (Resolution, bool) {
	e, ok := c.entries[key]
	if !ok {
		return Resolution{}, false
	}
	if !e.ResolvedAt.After(c.now().Add(-SearchCacheTTL)) {
		delete(c.entries, key)
		return Resolution{}, false
	}
	return Resolution{Package: e.Package, Font: e.IsFont}, true
}

// Put records a resolution in memory under key.
func (c *SearchCache) Put(key, pkg string, isFont bool) {
	if key == "" || pkg == "" {
		return
	}
	c.entries[key] = cacheEntry{
		Package:    pkg,
		ResolvedAt: c.now().UTC(),
		IsFont:     isFont,
	}
}

// Save atomically persists the non-expired search cache to disk.
func (c *SearchCache) Save() error {
	if c.path == "" {
		return nil
	}
	dir := filepath.Dir(c.path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("resolver: create cache dir %s: %w", dir, err)
	}
	data, err := json.MarshalIndent(c.entries, "", "  ")
	if err != nil {
		return fmt.Errorf("resolver: marshal cache: %w", err)
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(dir, "."+filepath.Base(c.path)+".recto-tmp-*")
	if err != nil {
		return fmt.Errorf("resolver: create temp cache file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("resolver: write temp cache: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("resolver: sync temp cache: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("resolver: close temp cache: %w", err)
	}
	if err := os.Rename(tmpPath, c.path); err != nil {
		return fmt.Errorf("resolver: rename cache %s: %w", c.path, err)
	}
	cleanup = false
	return nil
}
