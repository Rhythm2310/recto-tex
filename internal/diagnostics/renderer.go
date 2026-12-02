package diagnostics

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/Rhythm2310/recto-tex/internal/ui"
	"github.com/Rhythm2310/recto-tex/pkg/texlog"
)

// BuildReport defines the deterministic JSON output schema for --json mode (SPEC.md §5.3).
type BuildReport struct {
	Success           bool                `json:"success"`
	PDFPath           string              `json:"pdf_path"`
	Pages             int                 `json:"pages"`
	Passes            int                 `json:"passes"`
	DurationMs        int64               `json:"duration_ms"`
	InstalledPackages []string            `json:"installed_packages"`
	Diagnostics       []texlog.Diagnostic `json:"diagnostics"`
}

// Render writes translated and filtered errors, warnings, and box warnings to w
// using the Pressroom Lunar Rust/Clang-style diagnostic card layout.
func Render(w io.Writer, theme *ui.Theme, projectRoot string, filtered FilteredResult) {
	if theme == nil {
		theme = ui.NewTheme(ui.ThemeOptions{Out: w, ErrOut: w, NoColor: true})
	}

	for i, d := range filtered.Errors {
		if i > 0 {
			_, _ = fmt.Fprintln(w)
		}
		renderErrorCard(w, theme, projectRoot, d)
	}

	for _, warn := range filtered.Warnings {
		renderCompactNotice(w, theme, warn)
	}
	if filtered.SuppressedWarnings > 0 {
		word := "warnings"
		if filtered.SuppressedWarnings == 1 {
			word = "warning"
		}
		_, _ = fmt.Fprintln(w, theme.Render(theme.Muted, fmt.Sprintf("... and %d more %s (pass --verbose to inspect all)", filtered.SuppressedWarnings, word)))
	}

	for _, box := range filtered.BoxWarnings {
		renderCompactNotice(w, theme, box)
	}
}

// RenderJSON encodes report as deterministic indented JSON to w.
func RenderJSON(w io.Writer, report BuildReport) error {
	if report.InstalledPackages == nil {
		report.InstalledPackages = []string{}
	}
	if report.Diagnostics == nil {
		report.Diagnostics = []texlog.Diagnostic{}
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(report); err != nil {
		return fmt.Errorf("diagnostics: encode JSON report: %w", err)
	}
	return nil
}

func renderErrorCard(w io.Writer, theme *ui.Theme, projectRoot string, d texlog.Diagnostic) {
	code := d.Code
	if code == "" {
		code = "E0100"
	}
	title := d.Title
	if title == "" {
		title = d.Message
	}

	headerPrefix := theme.Render(theme.Err, fmt.Sprintf("error[%s]:", code))
	headerTitle := theme.Render(theme.Bold, title)
	_, _ = fmt.Fprintf(w, "%s %s\n", headerPrefix, headerTitle)

	snip := LoadContext(projectRoot, d)
	gutterWidth := 2
	for _, ln := range snip.Lines {
		if n := len(strconv.Itoa(ln.Number)); n > gutterWidth {
			gutterWidth = n
		}
	}

	pad := strings.Repeat(" ", gutterWidth)
	corner := "┌─"
	bar := "│"
	if theme.ASCIIFallback() {
		corner = "+-"
		bar = "|"
	}
	gutterBar := theme.Render(theme.Accent, bar)

	loc := formatLocation(d.Span, snip)
	if loc != "" {
		_, _ = fmt.Fprintf(w, "%s%s %s\n", pad, theme.Render(theme.Accent, corner), theme.Render(theme.Bold, loc))
	}

	if len(snip.Lines) > 0 {
		_, _ = fmt.Fprintf(w, "%s%s\n", pad, gutterBar)
		for _, ln := range snip.Lines {
			numStr := theme.Render(theme.Muted, fmt.Sprintf("%*d", gutterWidth, ln.Number))
			_, _ = fmt.Fprintf(w, "%s %s %s\n", numStr, gutterBar, ln.Text)

			if ln.Number == snip.TargetLine && snip.Column > 0 {
				caretLen := snip.Length
				if caretLen <= 0 {
					caretLen = 1
				}
				caretSpaces := strings.Repeat(" ", snip.Column-1)
				carets := strings.Repeat("^", caretLen)
				if snip.CaretLabel != "" {
					carets += " " + snip.CaretLabel
				}
				_, _ = fmt.Fprintf(w, "%s %s %s%s\n", pad, gutterBar, caretSpaces, theme.Render(theme.Err, carets))
			}
		}
		_, _ = fmt.Fprintf(w, "%s%s\n", pad, gutterBar)
	}

	if d.Note != "" {
		for idx, noteLine := range strings.Split(d.Note, "\n") {
			if idx == 0 {
				_, _ = fmt.Fprintf(w, "%s= note: %s\n", pad, noteLine)
			} else {
				_, _ = fmt.Fprintf(w, "%s        %s\n", pad, noteLine)
			}
		}
	}
	if d.Help != "" {
		_, _ = fmt.Fprintf(w, "%s%s %s\n", pad, theme.Render(theme.Hint, "= help:"), d.Help)
	}
}

func renderCompactNotice(w io.Writer, theme *ui.Theme, d texlog.Diagnostic) {
	loc := strings.TrimPrefix(d.Span.File, "./")
	if loc != "" && d.Span.Line > 0 {
		loc = fmt.Sprintf("%s:%d: ", loc, d.Span.Line)
	} else if loc != "" {
		loc += ": "
	}
	_, _ = fmt.Fprintln(w, theme.FormatWarning(loc+d.Message))
}

func formatLocation(sp texlog.Span, snip SourceSnippet) string {
	file := strings.TrimPrefix(sp.File, "./")
	var base string
	switch {
	case file != "" && sp.Line > 0 && snip.Column > 0:
		base = fmt.Sprintf("%s:%d:%d", file, sp.Line, snip.Column)
	case file != "" && sp.Line > 0:
		base = fmt.Sprintf("%s:%d", file, sp.Line)
	case file != "":
		base = file
	}
	if snip.ExpandedMacroContext {
		if base != "" {
			return base + " [expanded macro context]"
		}
		return "[expanded macro context]"
	}
	return base
}
