package ui_test

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/Rhythm2310/recto-tex/internal/ui"
)

func TestThemeColorAndFallbackDetection(t *testing.T) {
	tests := []struct {
		name      string
		opts      ui.ThemeOptions
		env       map[string]string
		isTTY     bool
		wantColor bool
		wantASCII bool
	}{
		{
			name:      "interactive tty without disable flags",
			opts:      ui.ThemeOptions{},
			env:       map[string]string{},
			isTTY:     true,
			wantColor: true,
			wantASCII: false,
		},
		{
			name:      "non-tty disables color and interactivity",
			opts:      ui.ThemeOptions{},
			env:       map[string]string{},
			isTTY:     false,
			wantColor: false,
			wantASCII: false,
		},
		{
			name:      "NO_COLOR disables color on tty",
			opts:      ui.ThemeOptions{},
			env:       map[string]string{"NO_COLOR": "1"},
			isTTY:     true,
			wantColor: false,
			wantASCII: false,
		},
		{
			name:      "RECTO_NO_COLOR disables color on tty",
			opts:      ui.ThemeOptions{},
			env:       map[string]string{"RECTO_NO_COLOR": "true"},
			isTTY:     true,
			wantColor: false,
			wantASCII: false,
		},
		{
			name:      "TERM=dumb disables color and uses ASCII glyphs",
			opts:      ui.ThemeOptions{},
			env:       map[string]string{"TERM": "dumb"},
			isTTY:     true,
			wantColor: false,
			wantASCII: true,
		},
		{
			name:      "--no-color flag disables color",
			opts:      ui.ThemeOptions{NoColor: true},
			env:       map[string]string{},
			isTTY:     true,
			wantColor: false,
			wantASCII: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			opts := tc.opts
			opts.Out = &out
			opts.ErrOut = &errOut
			opts.Getenv = func(k string) string { return tc.env[k] }
			opts.IsTTY = func(io.Writer) bool { return tc.isTTY }

			theme := ui.NewTheme(opts)
			if theme.ColorEnabled() != tc.wantColor {
				t.Fatalf("ColorEnabled() = %v, want %v", theme.ColorEnabled(), tc.wantColor)
			}
			if theme.ASCIIFallback() != tc.wantASCII {
				t.Fatalf("ASCIIFallback() = %v, want %v", theme.ASCIIFallback(), tc.wantASCII)
			}

			msg := theme.FormatBuildSuccess("thesis.pdf", 42, 3, 1940*time.Millisecond)
			if !tc.wantColor && strings.Contains(msg, "\x1b[") {
				t.Fatalf("expected zero ANSI escapes when color disabled, got %q", msg)
			}
			if !strings.Contains(msg, "Built thesis.pdf (42 pages, 3 passes, 1.94s)") {
				t.Fatalf("unexpected success message: %q", msg)
			}
			if tc.wantASCII && strings.Contains(msg, "✓") {
				t.Fatalf("expected ASCII fallback glyph instead of Unicode checkmark, got %q", msg)
			}
			if !tc.wantASCII && !strings.Contains(msg, "✓") {
				t.Fatalf("expected ✓ glyph, got %q", msg)
			}
		})
	}
}

func TestPressroomLunarPaletteValues(t *testing.T) {
	if ui.ColorLunarAccent.Dark != "#8EA8FF" || ui.ColorLunarAccent.Light != "#3B5BDB" {
		t.Fatalf("unexpected LunarAccent: %+v", ui.ColorLunarAccent)
	}
	if ui.ColorInkSuccess.Dark != "#63E6BE" || ui.ColorInkSuccess.Light != "#0CA678" {
		t.Fatalf("unexpected InkSuccess: %+v", ui.ColorInkSuccess)
	}
	if ui.ColorAmberWarn.Dark != "#FFD43B" || ui.ColorAmberWarn.Light != "#E67700" {
		t.Fatalf("unexpected AmberWarn: %+v", ui.ColorAmberWarn)
	}
	if ui.ColorVermilionErr.Dark != "#FF6B6B" || ui.ColorVermilionErr.Light != "#C92A2A" {
		t.Fatalf("unexpected VermilionErr: %+v", ui.ColorVermilionErr)
	}
	if ui.ColorHintCyan.Dark != "#66D9E8" || ui.ColorHintCyan.Light != "#0B7285" {
		t.Fatalf("unexpected HintCyan: %+v", ui.ColorHintCyan)
	}
	if ui.ColorGraphiteMute.Dark != "#868E96" || ui.ColorGraphiteMute.Light != "#6C757D" {
		t.Fatalf("unexpected GraphiteMute: %+v", ui.ColorGraphiteMute)
	}
	if ui.ColorPaperBold.Dark != "#F8F9FA" || ui.ColorPaperBold.Light != "#212529" {
		t.Fatalf("unexpected PaperBold: %+v", ui.ColorPaperBold)
	}
}

func TestSpinnerNonTTYAndQuiet(t *testing.T) {
	var out bytes.Buffer
	theme := ui.NewTheme(ui.ThemeOptions{
		Out:    &out,
		ErrOut: &out,
		Getenv: func(string) string { return "" },
		IsTTY:  func(io.Writer) bool { return false },
	})

	sp := ui.NewSpinner(theme, "pass 1/6 · compiling")
	sp.Start()
	sp.Update("pass 2/6 · resolving bibliography (biber)")
	sp.Update("pass 2/6 · resolving bibliography (biber)") // duplicate transition should not spam
	sp.Stop("")

	got := out.String()
	if strings.Contains(got, "\r") || strings.Contains(got, "\x1b[") {
		t.Fatalf("non-TTY spinner must not emit CR or ANSI escapes, got %q", got)
	}
	if strings.Count(got, "resolving bibliography (biber)") != 1 {
		t.Fatalf("expected deduplicated transition line, got %q", got)
	}

	var quietOut bytes.Buffer
	quietTheme := ui.NewTheme(ui.ThemeOptions{
		Out:    &quietOut,
		ErrOut: &quietOut,
		Quiet:  true,
		Getenv: func(string) string { return "" },
		IsTTY:  func(io.Writer) bool { return false },
	})
	qsp := ui.NewSpinner(quietTheme, "pass 1/6")
	qsp.Start()
	qsp.Stop("done")
	if quietOut.Len() != 0 {
		t.Fatalf("expected silent output in --quiet mode, got %q", quietOut.String())
	}
}

func TestProgressBarRendering(t *testing.T) {
	var out bytes.Buffer
	theme := ui.NewTheme(ui.ThemeOptions{
		Out:    &out,
		ErrOut: &out,
		Getenv: func(string) string { return "" },
		IsTTY:  func(io.Writer) bool { return false },
	})

	pb := ui.NewProgress(theme, "Downloading TinyTeX v2026.12 (linux/arm64)", 1000)
	pb.Add(500)
	pb.Finish()

	got := out.String()
	if !strings.Contains(got, "Downloading TinyTeX v2026.12 (linux/arm64)") {
		t.Fatalf("missing progress label, got %q", got)
	}
	if !strings.Contains(got, "100%") {
		t.Fatalf("expected 100%% completion notice in CI mode, got %q", got)
	}
}
