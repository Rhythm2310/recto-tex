package watcher

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

// TreeWatcher manages recursive fsnotify watches on a project tree plus
// external input files discovered via LuaLaTeX's .fls recorder file.
type TreeWatcher struct {
	absRoot   string
	filter    *IgnoreFilter
	fsw       *fsnotify.Watcher
	debouncer *Debouncer

	mu           sync.RWMutex
	watchedDirs  map[string]bool
	externalDeps map[string]bool
	closed       bool
}

// NewTreeWatcher initializes a recursive fsnotify watcher over projectRoot.
func NewTreeWatcher(
	projectRoot string,
	filter *IgnoreFilter,
	debounceWindow time.Duration,
	onChange func([]string),
) (*TreeWatcher, error) {
	absRoot, err := filepath.Abs(projectRoot)
	if err != nil {
		return nil, fmt.Errorf("watcher: resolve root %s: %w", projectRoot, err)
	}
	absRoot = filepath.Clean(absRoot)

	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, fmt.Errorf("watcher: create fsnotify watcher: %w", err)
	}

	tw := &TreeWatcher{
		absRoot:      absRoot,
		filter:       filter,
		fsw:          fsw,
		debouncer:    NewDebouncer(debounceWindow, filter, onChange, nil),
		watchedDirs:  make(map[string]bool),
		externalDeps: make(map[string]bool),
	}

	if err := tw.addTree(absRoot); err != nil {
		_ = fsw.Close()
		tw.debouncer.Stop()
		return nil, err
	}
	return tw, nil
}

// Run processes filesystem events until ctx is canceled or Close is called.
func (tw *TreeWatcher) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			tw.debouncer.Stop()
			return
		case ev, ok := <-tw.fsw.Events:
			if !ok {
				tw.debouncer.Stop()
				return
			}
			tw.handleEvent(ev)
		case _, ok := <-tw.fsw.Errors:
			if !ok {
				tw.debouncer.Stop()
				return
			}
		}
	}
}

// Close stops the debouncer and closes the underlying fsnotify watcher.
func (tw *TreeWatcher) Close() error {
	tw.mu.Lock()
	if tw.closed {
		tw.mu.Unlock()
		return nil
	}
	tw.closed = true
	tw.mu.Unlock()

	tw.debouncer.Stop()
	return tw.fsw.Close()
}

// SyncFLSDeps reads INPUT entries from flsPath and watches external files
// outside ProjectRoot (excluding texmf-dist / texRoot).
func (tw *TreeWatcher) SyncFLSDeps(flsPath, texRoot string) error {
	deps := ParseFLSInputs(flsPath, tw.absRoot, texRoot)
	for _, dep := range deps {
		if isUnderDir(tw.absRoot, dep) {
			continue
		}
		cleanDep := filepath.Clean(dep)
		tw.mu.Lock()
		tw.externalDeps[cleanDep] = true
		tw.mu.Unlock()

		parentDir := filepath.Dir(cleanDep)
		if err := tw.addDirWatch(parentDir); err != nil {
			return err
		}
	}
	return nil
}

func (tw *TreeWatcher) handleEvent(ev fsnotify.Event) {
	cleanPath := filepath.Clean(ev.Name)

	if ev.Has(fsnotify.Create) {
		if info, err := os.Stat(cleanPath); err == nil && info.IsDir() {
			if tw.filter == nil || !tw.filter.ShouldIgnore(cleanPath) {
				if isUnderDir(tw.absRoot, cleanPath) {
					_ = tw.addTree(cleanPath)
				}
			}
			return
		}
	}

	if !ev.Has(fsnotify.Write) && !ev.Has(fsnotify.Create) && !ev.Has(fsnotify.Remove) && !ev.Has(fsnotify.Rename) {
		return
	}

	if !isUnderDir(tw.absRoot, cleanPath) {
		tw.mu.RLock()
		isExt := tw.externalDeps[cleanPath]
		tw.mu.RUnlock()
		if !isExt {
			return
		}
	}

	tw.debouncer.Trigger(cleanPath)
}

func (tw *TreeWatcher) addTree(dir string) error {
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		if p != tw.absRoot && tw.filter != nil && tw.filter.ShouldIgnore(p) {
			return filepath.SkipDir
		}
		return tw.addDirWatch(p)
	})
}

func (tw *TreeWatcher) addDirWatch(dir string) error {
	clean := filepath.Clean(dir)
	tw.mu.Lock()
	if tw.watchedDirs[clean] || tw.closed {
		tw.mu.Unlock()
		return nil
	}
	tw.watchedDirs[clean] = true
	tw.mu.Unlock()

	if err := tw.fsw.Add(clean); err != nil {
		tw.mu.Lock()
		delete(tw.watchedDirs, clean)
		tw.mu.Unlock()
		return fmt.Errorf("watcher: add watch %s: %w", clean, err)
	}
	return nil
}

// ParseFLSInputs extracts non-TeX-tree INPUT file paths from a TeX .fls file.
func ParseFLSInputs(flsPath, projectRoot, texRoot string) []string {
	// #nosec G304 -- flsPath is inside Recto's isolated CacheDir.
	raw, err := os.ReadFile(filepath.Clean(flsPath))
	if err != nil {
		return nil
	}

	cleanRoot := filepath.Clean(projectRoot)
	cleanTexRoot := ""
	if texRoot != "" {
		cleanTexRoot = filepath.Clean(texRoot)
	}

	pwd := cleanRoot
	seen := make(map[string]bool)
	var out []string

	for _, line := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
		if strings.HasPrefix(line, "PWD ") {
			if p := strings.TrimSpace(strings.TrimPrefix(line, "PWD ")); p != "" {
				pwd = filepath.Clean(p)
			}
			continue
		}
		if !strings.HasPrefix(line, "INPUT ") {
			continue
		}
		p := strings.TrimSpace(strings.TrimPrefix(line, "INPUT "))
		if p == "" {
			continue
		}
		if !filepath.IsAbs(p) {
			p = filepath.Join(pwd, p)
		}
		p = filepath.Clean(p)
		slash := strings.ToLower(filepath.ToSlash(p))
		if strings.Contains(slash, "/texmf-dist/") || strings.Contains(slash, "/texmf-var/") {
			continue
		}
		if cleanTexRoot != "" && isUnderDir(cleanTexRoot, p) {
			continue
		}
		if strings.Contains(slash, "/.recto/") {
			continue
		}
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

func isUnderDir(root, candidate string) bool {
	rel, err := filepath.Rel(root, candidate)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
