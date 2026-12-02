package diagnostics_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Rhythm2310/recto-tex/internal/diagnostics"
	"github.com/Rhythm2310/recto-tex/pkg/texlog"
)

func TestLoadContextExtractsWindowExpandsTabsAndAlignsCaret(t *testing.T) {
	root := t.TempDir()
	chapDir := filepath.Join(root, "chapters")
	if err := os.MkdirAll(chapDir, 0o750); err != nil {
		t.Fatal(err)
	}

	tex := strings.Join([]string{
		`\section{Intro}`,
		`Modern typesetting demands both typographic rigor and`,
		`effortless reproducibility across platforms.`,
		"\t" + `In particular, \textblod{micro-typography} elevates readability`,
		`when paired with native OpenType font shaping.`,
		`Final line.`,
	}, "\n") + "\n"

	if err := os.WriteFile(filepath.Join(chapDir, "introduction.tex"), []byte(tex), 0o600); err != nil {
		t.Fatal(err)
	}

	d := diagnostics.Translate(texlog.Diagnostic{
		Severity:  texlog.SeverityError,
		Message:   "Undefined control sequence.",
		Span:      texlog.Span{File: "./chapters/introduction.tex", Line: 4},
		TeXBefore: "...ticular, \\textblod",
		TeXAfter:  "{micro-typography} elevates readability",
	})

	snip := diagnostics.LoadContext(root, d)
	if snip.ExpandedMacroContext {
		t.Fatal("expected real file context, not expanded macro fallback")
	}
	if len(snip.Lines) != 5 { // lines 2..6 (L-2 .. L+2)
		t.Fatalf("expected 5 context lines, got %d (%+v)", len(snip.Lines), snip.Lines)
	}
	if snip.Lines[0].Number != 2 || snip.Lines[4].Number != 6 {
		t.Fatalf("unexpected line window: %d..%d", snip.Lines[0].Number, snip.Lines[4].Number)
	}
	// Tab expanded to 4 spaces: "    In particular, \textblod{..."
	// 1-based column of `\textblod`: 4 + len("In particular, ") + 1 = 4 + 15 + 1 = 20
	if snip.Column != 20 {
		t.Fatalf("Column = %d, want 20 (line=%q)", snip.Column, snip.Lines[2].Text)
	}
	if snip.Length != len(`\textblod`) {
		t.Fatalf("Length = %d, want %d", snip.Length, len(`\textblod`))
	}
	if snip.CaretLabel != "unknown command" {
		t.Fatalf("CaretLabel = %q, want 'unknown command'", snip.CaretLabel)
	}
}

func TestLoadContextFallsBackToExpandedMacroContext(t *testing.T) {
	d := diagnostics.Translate(texlog.Diagnostic{
		Severity:  texlog.SeverityError,
		Message:   "Missing $ inserted.",
		Span:      texlog.Span{File: "./nonexistent.tex", Line: 99},
		TeXBefore: "The variable x_i",
		TeXAfter:  "is scalar.",
	})

	snip := diagnostics.LoadContext(t.TempDir(), d)
	if !snip.ExpandedMacroContext {
		t.Fatal("expected ExpandedMacroContext=true for unreadable file")
	}
	if len(snip.Lines) != 1 || !strings.Contains(snip.Lines[0].Text, "The variable x_i") {
		t.Fatalf("unexpected fallback lines: %+v", snip.Lines)
	}
	if snip.Column <= 0 {
		t.Fatalf("expected positive caret column in fallback context, got %d", snip.Column)
	}
}
