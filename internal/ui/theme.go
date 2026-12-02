// Package ui implements the Pressroom Lunar terminal theme, TTY/CI spinner,
// and byte-progress renderer with NO_COLOR and non-TTY fallbacks.
package ui

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"golang.org/x/term"
)

// Pressroom Lunar adaptive color tokens from docs/BRAND.md.
var (
	ColorLunarAccent  = lipgloss.AdaptiveColor{Dark: "#8EA8FF", Light: "#3B5BDB"}
	ColorInkSuccess   = lipgloss.AdaptiveColor{Dark: "#63E6BE", Light: "#0CA678"}
	ColorAmberWarn    = lipgloss.AdaptiveColor{Dark: "#FFD43B", Light: "#E67700"}
	ColorVermilionErr = lipgloss.AdaptiveColor{Dark: "#FF6B6B", Light: "#C92A2A"}
	ColorHintCyan     = lipgloss.AdaptiveColor{Dark: "#66D9E8", Light: "#0B7285"}
	ColorGraphiteMute = lipgloss.AdaptiveColor{Dark: "#868E96", Light: "#6C757D"}
	ColorPaperBold    = lipgloss.AdaptiveColor{Dark: "#F8F9FA", Light: "#212529"}
)

// ThemeOptions configures terminal capability detection for Theme.
type ThemeOptions struct {
	Out        io.Writer
	ErrOut     io.Writer
	NoColor    bool
	Quiet      bool
	Verbose    bool
	ForceASCII bool
	Getenv     func(string) string
	IsTTY      func(io.Writer) bool
}

// Theme holds adaptive Lipgloss styles and capability flags.
type Theme struct {
	out          io.Writer
	errOut       io.Writer
	quiet        bool
	verbose      bool
	colorEnabled bool
	interactive  bool
	ascii        bool

	Accent  lipgloss.Style
	Success lipgloss.Style
	Warn    lipgloss.Style
	Err     lipgloss.Style
	Hint    lipgloss.Style
	Muted   lipgloss.Style
	Bold    lipgloss.Style
}

// NewTheme detects terminal capabilities and constructs the Pressroom Lunar theme.
func NewTheme(opts ThemeOptions) *Theme {
	out := opts.Out
	if out == nil {
		out = os.Stdout
	}
	errOut := opts.ErrOut
	if errOut == nil {
		errOut = os.Stderr
	}
	getenv := opts.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	isTTY := opts.IsTTY
	if isTTY == nil {
		isTTY = defaultIsTTY
	}

	outTTY := isTTY(out)
	dumbTerm := strings.EqualFold(strings.TrimSpace(getenv("TERM")), "dumb")
	colorDisabled := opts.NoColor ||
		getenv("NO_COLOR") != "" ||
		getenv("RECTO_NO_COLOR") != "" ||
		dumbTerm ||
		!outTTY

	renderer := lipgloss.NewRenderer(out)
	t := &Theme{
		out:          out,
		errOut:       errOut,
		quiet:        opts.Quiet,
		verbose:      opts.Verbose,
		colorEnabled: !colorDisabled,
		interactive:  outTTY && !dumbTerm && !opts.Quiet,
		ascii:        dumbTerm || opts.ForceASCII,
		Accent:       renderer.NewStyle().Foreground(ColorLunarAccent),
		Success:      renderer.NewStyle().Foreground(ColorInkSuccess),
		Warn:         renderer.NewStyle().Foreground(ColorAmberWarn),
		Err:          renderer.NewStyle().Foreground(ColorVermilionErr),
		Hint:         renderer.NewStyle().Foreground(ColorHintCyan),
		Muted:        renderer.NewStyle().Foreground(ColorGraphiteMute),
		Bold:         renderer.NewStyle().Foreground(ColorPaperBold).Bold(true),
	}
	return t
}

func defaultIsTTY(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	return term.IsTerminal(int(f.Fd()))
}

func (t *Theme) Out() io.Writer     { return t.out }
func (t *Theme) ErrOut() io.Writer  { return t.errOut }
func (t *Theme) Quiet() bool        { return t.quiet }
func (t *Theme) Verbose() bool      { return t.verbose }
func (t *Theme) ColorEnabled() bool { return t.colorEnabled }
func (t *Theme) Interactive() bool  { return t.interactive }
func (t *Theme) ASCIIFallback() bool {
	return t.ascii
}

// Mark returns the lunar crescent brand glyph or its ASCII fallback.
func (t *Theme) Mark() string {
	if t.ascii {
		return ">"
	}
	return "◗"
}

// SuccessGlyph returns the checkmark glyph or ASCII fallback.
func (t *Theme) SuccessGlyph() string {
	if t.ascii {
		return "OK"
	}
	return "✓"
}

// WarnGlyph returns the warning glyph or ASCII fallback.
func (t *Theme) WarnGlyph() string {
	if t.ascii {
		return "!"
	}
	return "⚠"
}

// ErrGlyph returns the error glyph or ASCII fallback.
func (t *Theme) ErrGlyph() string {
	if t.ascii {
		return "x"
	}
	return "✗"
}

// DownloadGlyph returns the download/install glyph or ASCII fallback.
func (t *Theme) DownloadGlyph() string {
	if t.ascii {
		return "->"
	}
	return "↓"
}

// Render applies style only when ColorEnabled is true.
func (t *Theme) Render(style lipgloss.Style, text string) string {
	if !t.colorEnabled {
		return text
	}
	return style.Render(text)
}

// FormatBuildSuccess formats the single-line success summary per docs/BRAND.md.
func (t *Theme) FormatBuildSuccess(pdfName string, pages, passes int, elapsed time.Duration) string {
	passWord := "passes"
	if passes == 1 {
		passWord = "pass"
	}
	pageWord := "pages"
	if pages == 1 {
		pageWord = "page"
	}
	glyph := t.Render(t.Success, t.SuccessGlyph())
	body := fmt.Sprintf("Built %s (%d %s, %d %s, %.2fs)", pdfName, pages, pageWord, passes, passWord, elapsed.Seconds())
	return fmt.Sprintf("%s %s", glyph, body)
}

// FormatInstallNotice formats the package auto-install summary line.
func (t *Theme) FormatInstallNotice(pkgs []string, fontUpdated bool) string {
	glyph := t.Render(t.Hint, t.DownloadGlyph())
	suffix := ""
	if fontUpdated {
		suffix = " (updated font index)"
	}
	return fmt.Sprintf("%s Installed %s%s", glyph, strings.Join(pkgs, ", "), suffix)
}

// FormatWarning formats a single-line warning message.
func (t *Theme) FormatWarning(msg string) string {
	return fmt.Sprintf("%s %s", t.Render(t.Warn, t.WarnGlyph()), msg)
}

// FormatError formats a single-line error message.
func (t *Theme) FormatError(msg string) string {
	return fmt.Sprintf("%s %s", t.Render(t.Err, t.ErrGlyph()), msg)
}
