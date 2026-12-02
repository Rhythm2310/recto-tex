package diagnostics_test

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Rhythm2310/recto-tex/internal/diagnostics"
	"github.com/Rhythm2310/recto-tex/internal/ui"
	"github.com/Rhythm2310/recto-tex/pkg/texlog"
)

func TestRenderPlainCardMatchesBrandLayout(t *testing.T) {
	root := t.TempDir()
	chapDir := filepath.Join(root, "chapters")
	if err := os.MkdirAll(chapDir, 0o750); err != nil {
		t.Fatal(err)
	}

	var lines []string
	for i := 1; i <= 21; i++ {
		lines = append(lines, "% filler")
	}
	lines = append(lines,
		`Modern typesetting demands both typographic rigor and`,
		`effortless reproducibility across platforms.`,
		`In particular, \textblod{micro-typography} elevates readability`,
		`when paired with native OpenType font shaping.`,
	)
	if err := os.WriteFile(filepath.Join(chapDir, "introduction.tex"), []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	parsed := texlog.ParseResult{
		Fatal: true,
		Diagnostics: []texlog.Diagnostic{
			{
				Severity:  texlog.SeverityError,
				Message:   "Undefined control sequence.",
				Span:      texlog.Span{File: "./chapters/introduction.tex", Line: 24},
				TeXBefore: `In particular, \textblod`,
				TeXAfter:  `{micro-typography} elevates readability`,
			},
		},
	}

	filtered := diagnostics.Filter(parsed, diagnostics.FilterOptions{})

	var out bytes.Buffer
	plainTheme := ui.NewTheme(ui.ThemeOptions{
		Out:     &out,
		ErrOut:  &out,
		NoColor: true,
		Getenv:  func(string) string { return "" },
		IsTTY:   func(io.Writer) bool { return false },
	})

	diagnostics.Render(&out, plainTheme, root, filtered)
	got := strings.ReplaceAll(out.String(), "\r\n", "\n")

	want := strings.Join([]string{
		"error[E0101]: undefined control sequence `\\textblod`",
		"  ┌─ chapters/introduction.tex:24:16",
		"  │",
		"22 │ Modern typesetting demands both typographic rigor and",
		"23 │ effortless reproducibility across platforms.",
		"24 │ In particular, \\textblod{micro-typography} elevates readability",
		"   │                ^^^^^^^^^ unknown command",
		"25 │ when paired with native OpenType font shaping.",
		"  │",
		"  = note: LuaLaTeX encountered a macro that is neither built-in nor defined by any loaded package.",
		"  = help: did you mean `\\textbf`?",
		"",
	}, "\n")

	if got != want {
		t.Fatalf("rendered plain card mismatch.\n--- GOT ---\n%s\n--- WANT ---\n%s", got, want)
	}
}

func TestRenderANSICardAndWarningsAndJSON(t *testing.T) {
	t.Setenv("CLICOLOR_FORCE", "1")
	var ansiOut bytes.Buffer
	ansiTheme := ui.NewTheme(ui.ThemeOptions{
		Out:    &ansiOut,
		ErrOut: &ansiOut,
		Getenv: func(string) string { return "" },
		IsTTY:  func(io.Writer) bool { return true },
	})

	parsed := texlog.ParseResult{
		Fatal: true,
		Diagnostics: []texlog.Diagnostic{
			{
				Severity:  texlog.SeverityError,
				Message:   "Missing $ inserted.",
				Span:      texlog.Span{File: "./missing.tex", Line: 7},
				TeXBefore: "x_i",
				TeXAfter:  "is scalar",
			},
			{Severity: texlog.SeverityWarning, Message: "W1"},
			{Severity: texlog.SeverityWarning, Message: "W2"},
			{Severity: texlog.SeverityWarning, Message: "W3"},
			{Severity: texlog.SeverityWarning, Message: "W4"},
			{Severity: texlog.SeverityWarning, Message: "W5"},
			{Severity: texlog.SeverityWarning, Message: "W6"},
			{Severity: texlog.SeverityWarning, Message: "W7"},
			{Severity: texlog.SeverityWarning, Message: "W8"},
			{Severity: texlog.SeverityWarning, Message: "W9"},
			{Severity: texlog.SeverityWarning, Message: "W10"},
			{Severity: texlog.SeverityWarning, Message: "W11"},
		},
	}

	filtered := diagnostics.Filter(parsed, diagnostics.FilterOptions{})
	diagnostics.Render(&ansiOut, ansiTheme, t.TempDir(), filtered)
	gotANSI := ansiOut.String()
	if !strings.Contains(gotANSI, "\x1b[") {
		t.Fatalf("expected ANSI escape sequences when TTY+CLICOLOR_FORCE, got:\n%s", gotANSI)
	}
	if !strings.Contains(gotANSI, "[expanded macro context]") {
		t.Fatalf("expected [expanded macro context] fallback label, got:\n%s", gotANSI)
	}
	if !strings.Contains(gotANSI, "... and 1 more warning") {
		t.Fatalf("expected warning cap notice, got:\n%s", gotANSI)
	}

	var jsonOut bytes.Buffer
	report := diagnostics.BuildReport{
		Success:           false,
		PDFPath:           "",
		Pages:             0,
		Passes:            1,
		DurationMs:        (420 * time.Millisecond).Milliseconds(),
		InstalledPackages: []string{"pgf"},
		Diagnostics:       filtered.Errors,
	}
	if err := diagnostics.RenderJSON(&jsonOut, report); err != nil {
		t.Fatalf("RenderJSON() error: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(jsonOut.Bytes(), &decoded); err != nil {
		t.Fatalf("invalid JSON output: %v\n%s", err, jsonOut.String())
	}
	if decoded["success"] != false || decoded["passes"] != float64(1) {
		t.Fatalf("unexpected JSON fields: %+v", decoded)
	}
}
