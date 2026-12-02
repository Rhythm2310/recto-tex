// Package watcher implements recursive fsnotify watching, .fls dependency
// tracking, trailing-edge debouncing, and cancelable build-on-save loops.
package watcher

import (
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Timer abstracts a cancellable one-shot timer for deterministic testing.
type Timer interface {
	Stop() bool
}

// TimerFactory creates and starts a one-shot timer.
type TimerFactory func(d time.Duration, fn func()) Timer

func defaultTimerFactory(d time.Duration, fn func()) Timer {
	return time.AfterFunc(d, fn)
}

// IgnoreOptions configures default, .gitignore, and [watch].ignore rules.
type IgnoreOptions struct {
	ProjectRoot    string
	TargetPDF      string
	GitignoreLines []string
	ConfigIgnores  []string
}

// IgnoreFilter determines whether filesystem paths should be ignored by watch.
type IgnoreFilter struct {
	absRoot   string
	targetPDF string
	patterns  []string
}

var defaultBasePatterns = []string{
	".recto/**",
	".git/**",
	"*.synctex.gz",
	"*.log",
	"*~",
	"*.swp",
	"*.swo",
	".#*",
	"4913",
	"*.tmp",
	"#*#",
}

// LoadGitignoreLines reads .gitignore lines from projectRoot if present.
func LoadGitignoreLines(projectRoot string) []string {
	p := filepath.Join(projectRoot, ".gitignore")
	// #nosec G304 -- reads project .gitignore file.
	raw, err := os.ReadFile(filepath.Clean(p))
	if err != nil {
		return nil
	}
	return strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
}

// NewIgnoreFilter compiles ignore rules per SPEC.md §6.2.
func NewIgnoreFilter(opts IgnoreOptions) *IgnoreFilter {
	absRoot := opts.ProjectRoot
	if absRoot != "" {
		if a, err := filepath.Abs(absRoot); err == nil {
			absRoot = filepath.Clean(a)
		}
	}
	targetPDF := opts.TargetPDF
	if targetPDF != "" {
		if a, err := filepath.Abs(targetPDF); err == nil {
			targetPDF = filepath.Clean(a)
		}
	}

	var patterns []string
	patterns = append(patterns, defaultBasePatterns...)
	for _, line := range opts.GitignoreLines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "!") {
			continue
		}
		patterns = append(patterns, trimmed)
	}
	for _, p := range opts.ConfigIgnores {
		trimmed := strings.TrimSpace(p)
		if trimmed != "" {
			patterns = append(patterns, trimmed)
		}
	}

	return &IgnoreFilter{
		absRoot:   absRoot,
		targetPDF: targetPDF,
		patterns:  patterns,
	}
}

// ShouldIgnore returns true when p matches default, output, .gitignore, or
// user-configured ignore rules.
func (f *IgnoreFilter) ShouldIgnore(p string) bool {
	if f == nil || p == "" {
		return false
	}
	cleanAbs := filepath.Clean(p)
	if a, err := filepath.Abs(cleanAbs); err == nil {
		cleanAbs = filepath.Clean(a)
	}

	if f.targetPDF != "" && strings.EqualFold(cleanAbs, f.targetPDF) {
		return true
	}

	relSlash := filepath.ToSlash(cleanAbs)
	if f.absRoot != "" {
		if rel, err := filepath.Rel(f.absRoot, cleanAbs); err == nil && !strings.HasPrefix(rel, "..") {
			relSlash = filepath.ToSlash(rel)
		}
	}
	relSlash = strings.TrimPrefix(relSlash, "./")
	base := path.Base(relSlash)

	// Always skip .recto and .git directory trees regardless of nesting.
	for _, seg := range strings.Split(relSlash, "/") {
		if seg == ".recto" || seg == ".git" {
			return true
		}
	}

	for _, pat := range f.patterns {
		if matchIgnorePattern(pat, relSlash, base) {
			return true
		}
	}
	return false
}

func matchIgnorePattern(pattern, relSlash, base string) bool {
	pat := strings.TrimPrefix(filepath.ToSlash(pattern), "/")
	if pat == "" {
		return false
	}

	// Trailing slash means directory prefix (e.g., "build/").
	if strings.HasSuffix(pat, "/") {
		dir := strings.TrimSuffix(pat, "/")
		return relSlash == dir || strings.HasPrefix(relSlash, dir+"/") || strings.Contains("/"+relSlash+"/", "/"+dir+"/")
	}

	// Double-star suffix (e.g., "dist/**")
	if strings.HasSuffix(pat, "/**") {
		prefix := strings.TrimSuffix(pat, "/**")
		return relSlash == prefix || strings.HasPrefix(relSlash, prefix+"/")
	}

	if strings.Contains(pat, "/") {
		matched, _ := path.Match(pat, relSlash)
		return matched
	}

	if matched, _ := path.Match(pat, base); matched {
		return true
	}
	matched, _ := path.Match(pat, relSlash)
	return matched
}

// Debouncer coalesces rapid filesystem events into a single trailing-edge fire.
type Debouncer struct {
	window   time.Duration
	filter   *IgnoreFilter
	onFire   func([]string)
	newTimer TimerFactory

	mu      sync.Mutex
	timer   Timer
	dirty   map[string]struct{}
	stopped bool
	seq     uint64
}

// NewDebouncer constructs a trailing-edge Debouncer.
func NewDebouncer(window time.Duration, filter *IgnoreFilter, onFire func([]string), factory TimerFactory) *Debouncer {
	if window <= 0 {
		window = 150 * time.Millisecond
	}
	if factory == nil {
		factory = defaultTimerFactory
	}
	return &Debouncer{
		window:   window,
		filter:   filter,
		onFire:   onFire,
		newTimer: factory,
		dirty:    make(map[string]struct{}),
	}
}

// Trigger records a modified path (unless ignored) and resets the debounce timer.
func (d *Debouncer) Trigger(p string) {
	if d.filter != nil && d.filter.ShouldIgnore(p) {
		return
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stopped {
		return
	}
	d.dirty[filepath.Clean(p)] = struct{}{}
	if d.timer != nil {
		d.timer.Stop()
	}
	d.seq++
	seq := d.seq
	d.timer = d.newTimer(d.window, func() {
		d.fire(seq)
	})
}

func (d *Debouncer) fire(seq uint64) {
	d.mu.Lock()
	if d.stopped || seq != d.seq {
		d.mu.Unlock()
		return
	}
	paths := make([]string, 0, len(d.dirty))
	for p := range d.dirty {
		paths = append(paths, p)
	}
	d.dirty = make(map[string]struct{})
	d.timer = nil
	cb := d.onFire
	d.mu.Unlock()

	sort.Strings(paths)
	if cb != nil && len(paths) > 0 {
		cb(paths)
	}
}

// Stop halts pending timers and suppresses future triggers.
func (d *Debouncer) Stop() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.stopped = true
	if d.timer != nil {
		d.timer.Stop()
		d.timer = nil
	}
}
