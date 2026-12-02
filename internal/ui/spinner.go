package ui

import (
	"fmt"
	"sync"
	"time"
)

var (
	brailleFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	asciiFrames   = []string{"|", "/", "-", `\`}
)

// Spinner renders an in-place animated status line on interactive TTYs and
// deduplicated plain status transitions in non-TTY / CI environments.
type Spinner struct {
	theme   *Theme
	mu      sync.Mutex
	label   string
	lastLog string
	start   time.Time
	running bool
	stopCh  chan struct{}
	wg      sync.WaitGroup
}

// NewSpinner creates a Spinner bound to theme with an initial status label.
func NewSpinner(theme *Theme, label string) *Spinner {
	return &Spinner{
		theme: theme,
		label: label,
	}
}

// Start begins spinner animation (TTY) or logs the initial transition (non-TTY).
func (s *Spinner) Start() {
	if s.theme == nil || s.theme.Quiet() {
		return
	}

	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return
	}
	s.running = true
	s.start = time.Now()
	label := s.label

	if !s.theme.Interactive() {
		if label != "" && label != s.lastLog {
			s.lastLog = label
			_, _ = fmt.Fprintf(s.theme.Out(), "%s recto: %s\n", s.theme.Mark(), label)
		}
		s.mu.Unlock()
		return
	}

	s.stopCh = make(chan struct{})
	s.wg.Add(1)
	s.mu.Unlock()

	go s.loop()
}

// Update changes the active status label.
func (s *Spinner) Update(label string) {
	if s.theme == nil || s.theme.Quiet() {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.label = label
	if s.running && !s.theme.Interactive() && label != "" && label != s.lastLog {
		s.lastLog = label
		_, _ = fmt.Fprintf(s.theme.Out(), "%s recto: %s\n", s.theme.Mark(), label)
	}
}

// Stop halts the spinner, clears any transient TTY line, and optionally prints finalLine.
func (s *Spinner) Stop(finalLine string) {
	if s.theme == nil {
		return
	}

	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		if finalLine != "" && !s.theme.Quiet() {
			_, _ = fmt.Fprintln(s.theme.Out(), finalLine)
		}
		return
	}
	s.running = false
	stopCh := s.stopCh
	s.stopCh = nil
	s.mu.Unlock()

	if stopCh != nil {
		close(stopCh)
		s.wg.Wait()
		_, _ = fmt.Fprint(s.theme.Out(), "\r\x1b[2K")
	}

	if finalLine != "" && !s.theme.Quiet() {
		_, _ = fmt.Fprintln(s.theme.Out(), finalLine)
	}
}

func (s *Spinner) loop() {
	defer s.wg.Done()
	frames := brailleFrames
	if s.theme.ASCIIFallback() {
		frames = asciiFrames
	}

	ticker := time.NewTicker(80 * time.Millisecond)
	defer ticker.Stop()

	idx := 0
	s.drawFrame(frames[idx%len(frames)])
	for {
		select {
		case <-s.stopCh:
			return
		case <-ticker.C:
			idx++
			s.drawFrame(frames[idx%len(frames)])
		}
	}
}

func (s *Spinner) drawFrame(frame string) {
	s.mu.Lock()
	label := s.label
	elapsed := time.Since(s.start)
	s.mu.Unlock()

	glyph := s.theme.Render(s.theme.Accent, frame)
	line := fmt.Sprintf("\r\x1b[2K%s recto · %s · %.1fs", glyph, label, elapsed.Seconds())
	_, _ = fmt.Fprint(s.theme.Out(), line)
}
