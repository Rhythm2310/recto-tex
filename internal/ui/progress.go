package ui

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

// Progress renders streaming download byte progress in TTY or CI-friendly form.
type Progress struct {
	theme         *Theme
	label         string
	total         int64
	current       int64
	start         time.Time
	lastDraw      time.Time
	lastMilestone int
	finished      bool
	mu            sync.Mutex
}

// NewProgress creates a Progress tracker for total bytes (0 if unknown).
func NewProgress(theme *Theme, label string, totalBytes int64) *Progress {
	return &Progress{
		theme:         theme,
		label:         label,
		total:         totalBytes,
		start:         time.Now(),
		lastMilestone: -1,
	}
}

// Add increments downloaded byte count and refreshes output when appropriate.
func (p *Progress) Add(n int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.current += n
	p.renderLocked(false)
}

// Set updates the downloaded byte count to current and refreshes output.
func (p *Progress) Set(current int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.current = current
	p.renderLocked(false)
}

// Finish completes the progress display cleanly.
func (p *Progress) Finish() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.finished {
		return
	}
	if p.total > 0 && p.current < p.total {
		p.current = p.total
	}
	p.finished = true
	p.renderLocked(true)
}

func (p *Progress) renderLocked(final bool) {
	if p.theme == nil || p.theme.Quiet() {
		return
	}

	elapsed := time.Since(p.start).Seconds()
	if elapsed <= 0 {
		elapsed = 0.001
	}
	rateMB := float64(p.current) / (1024 * 1024) / elapsed

	if !p.theme.Interactive() {
		pct := 100
		if p.total > 0 {
			pct = int(p.current * 100 / p.total)
			if pct > 100 {
				pct = 100
			}
		}
		milestone := (pct / 25) * 25
		if final {
			milestone = 100
		}
		if milestone > p.lastMilestone && (milestone > 0 || final) {
			p.lastMilestone = milestone
			if p.total > 0 {
				_, _ = fmt.Fprintf(p.theme.Out(), "%s %s  %d%%  %s / %s\n",
					p.theme.Mark(), p.label, milestone, formatMB(p.current), formatMB(p.total))
			} else {
				_, _ = fmt.Fprintf(p.theme.Out(), "%s %s  %s\n",
					p.theme.Mark(), p.label, formatMB(p.current))
			}
		}
		return
	}

	now := time.Now()
	if !final && !p.lastDraw.IsZero() && now.Sub(p.lastDraw) < 80*time.Millisecond {
		return
	}
	p.lastDraw = now

	mark := p.theme.Render(p.theme.Accent, p.theme.Mark())
	if p.total > 0 {
		pct := float64(p.current) / float64(p.total)
		if pct > 1 {
			pct = 1
		}
		const width = 20
		filled := int(pct * width)
		bar := renderBar(filled, width, p.theme.ASCIIFallback())
		_, _ = fmt.Fprintf(p.theme.Out(), "\r\x1b[2K%s %s  %s  %3d%%  %s / %s  %.1f MB/s",
			mark, p.label, bar, int(pct*100), formatMB(p.current), formatMB(p.total), rateMB)
	} else {
		_, _ = fmt.Fprintf(p.theme.Out(), "\r\x1b[2K%s %s  %s  %.1f MB/s",
			mark, p.label, formatMB(p.current), rateMB)
	}
	if final {
		_, _ = fmt.Fprintln(p.theme.Out())
	}
}

func renderBar(filled, width int, ascii bool) string {
	if filled < 0 {
		filled = 0
	}
	if filled > width {
		filled = width
	}
	if ascii {
		return "[" + strings.Repeat("#", filled) + strings.Repeat("-", width-filled) + "]"
	}
	if filled >= width {
		return strings.Repeat("━", width)
	}
	if filled == 0 {
		return "╸" + strings.Repeat("━", width-1)
	}
	return strings.Repeat("━", filled) + "╸" + strings.Repeat("━", width-filled-1)
}

func formatMB(bytes int64) string {
	return fmt.Sprintf("%.1f MB", float64(bytes)/(1024*1024))
}
