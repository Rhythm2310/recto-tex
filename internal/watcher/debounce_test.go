package watcher_test

import (
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Rhythm2310/recto-tex/internal/watcher"
)

func TestIgnoreFilterDefaultsGitignoreAndWatchConfig(t *testing.T) {
	root := t.TempDir()
	filter := watcher.NewIgnoreFilter(watcher.IgnoreOptions{
		ProjectRoot:      root,
		TargetPDF:        filepath.Join(root, "main.pdf"),
		GitignoreLines:   []string{"# comment", "build/", "*.generated.tex"},
		ConfigIgnores:    []string{"dist/**", "*.bak"},
	})

	ignored := []string{
		filepath.Join(root, ".recto", "cache", "abc", "main.aux"),
		filepath.Join(root, ".git", "index"),
		filepath.Join(root, "main.pdf"),
		filepath.Join(root, "main.synctex.gz"),
		filepath.Join(root, "main.log"),
		filepath.Join(root, "chapters", "intro.tex~"),
		filepath.Join(root, "chapters", ".intro.tex.swp"),
		filepath.Join(root, "chapters", ".#intro.tex"),
		filepath.Join(root, "4913"),
		filepath.Join(root, "temp.tmp"),
		filepath.Join(root, "build", "out.tex"),
		filepath.Join(root, "tables.generated.tex"),
		filepath.Join(root, "dist", "sub", "a.tex"),
		filepath.Join(root, "notes.bak"),
	}
	for _, p := range ignored {
		if !filter.ShouldIgnore(p) {
			t.Fatalf("expected %q to be ignored", p)
		}
	}

	watched := []string{
		filepath.Join(root, "main.tex"),
		filepath.Join(root, "chapters", "intro.tex"),
		filepath.Join(root, "references.bib"),
		filepath.Join(root, "figures", "diagram.pdf"),
	}
	for _, p := range watched {
		if filter.ShouldIgnore(p) {
			t.Fatalf("did not expect %q to be ignored", p)
		}
	}
}

type fakeTimer struct {
	mu      sync.Mutex
	fn      func()
	stopped bool
}

func (f *fakeTimer) Stop() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	wasActive := !f.stopped
	f.stopped = true
	return wasActive
}

func (f *fakeTimer) Fire() {
	f.mu.Lock()
	stopped := f.stopped
	fn := f.fn
	f.stopped = true
	f.mu.Unlock()
	if !stopped && fn != nil {
		fn()
	}
}

func TestDebouncerCoalescesBurstIntoSingleTrailingFire(t *testing.T) {
	root := t.TempDir()
	filter := watcher.NewIgnoreFilter(watcher.IgnoreOptions{
		ProjectRoot: root,
		TargetPDF:   filepath.Join(root, "main.pdf"),
	})

	var mu sync.Mutex
	var timers []*fakeTimer
	var firedBatches [][]string

	db := watcher.NewDebouncer(150*time.Millisecond, filter, func(paths []string) {
		mu.Lock()
		firedBatches = append(firedBatches, paths)
		mu.Unlock()
	}, func(_ time.Duration, fn func()) watcher.Timer {
		ft := &fakeTimer{fn: fn}
		mu.Lock()
		timers = append(timers, ft)
		mu.Unlock()
		return ft
	})
	defer db.Stop()

	// Rapid burst of 3 valid saves + 1 ignored swap file
	db.Trigger(filepath.Join(root, "main.tex"))
	db.Trigger(filepath.Join(root, "main.tex.swp")) // ignored -> must not reset or fire
	db.Trigger(filepath.Join(root, "chapters", "intro.tex"))
	db.Trigger(filepath.Join(root, "main.tex"))

	mu.Lock()
	if len(timers) != 3 {
		mu.Unlock()
		t.Fatalf("expected 3 timer resets for 3 non-ignored events, got %d", len(timers))
	}
	t0, t1, t2 := timers[0], timers[1], timers[2]
	mu.Unlock()

	// Firing superseded timers does nothing; firing latest emits deduplicated batch once.
	t0.Fire()
	t1.Fire()
	t2.Fire()

	mu.Lock()
	defer mu.Unlock()
	if len(firedBatches) != 1 {
		t.Fatalf("expected 1 coalesced fire, got %d (%v)", len(firedBatches), firedBatches)
	}
	if len(firedBatches[0]) != 2 {
		t.Fatalf("expected 2 unique paths in batch, got %v", firedBatches[0])
	}
}
