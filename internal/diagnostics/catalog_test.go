package diagnostics_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Rhythm2310/recto-tex/internal/diagnostics"
	"github.com/Rhythm2310/recto-tex/pkg/manifest"
	"github.com/Rhythm2310/recto-tex/pkg/texlog"
)

func TestCatalogTranslatesAllCoreSignatures(t *testing.T) {
	tests := []struct {
		name     string
		input    texlog.Diagnostic
		wantCode string
		wantHelp string
		wantTitle string
	}{
		{
			name: "E0101 undefined control sequence with Levenshtein suggestion",
			input: texlog.Diagnostic{
				Severity:  texlog.SeverityError,
				Message:   "Undefined control sequence.",
				TeXBefore: `In particular, \textblod`,
			},
			wantCode:  "E0101",
			wantTitle: "undefined control sequence `\\textblod`",
			wantHelp:  "did you mean `\\textbf`?",
		},
		{
			name: "E0102 missing dollar",
			input: texlog.Diagnostic{
				Severity:  texlog.SeverityError,
				Message:   "Missing $ inserted.",
				TeXBefore: "The variable x_i",
			},
			wantCode: "E0102",
			wantHelp: "$...$",
		},
		{
			name: "E0103 extra brace",
			input: texlog.Diagnostic{
				Severity: texlog.SeverityError,
				Message:  "Extra }, or forgotten $.",
			},
			wantCode: "E0103",
			wantHelp: "extra `}`",
		},
		{
			name: "E0104 file ended while scanning",
			input: texlog.Diagnostic{
				Severity: texlog.SeverityError,
				Message:  `File ended while scanning use of \textbf.`,
			},
			wantCode: "E0104",
			wantHelp: `\textbf`,
		},
		{
			name: "E0105 mismatched begin/end",
			input: texlog.Diagnostic{
				Severity: texlog.SeverityError,
				Message:  `\begin{align} on input line 18 ended by \end{equation}.`,
				Span:     texlog.Span{Line: 22},
			},
			wantCode: "E0105",
			wantHelp: "align",
		},
		{
			name: "E0106 misplaced alignment tab",
			input: texlog.Diagnostic{
				Severity: texlog.SeverityError,
				Message:  "Misplaced alignment tab character &.",
			},
			wantCode: "E0106",
			wantHelp: `\&`,
		},
		{
			name: "E0107 undefined environment suggests package",
			input: texlog.Diagnostic{
				Severity: texlog.SeverityError,
				Message:  "LaTeX Error: Environment tikzpicture undefined.",
			},
			wantCode: "E0107",
			wantHelp: "tikz",
		},
		{
			name: "E0201 fontspec missing font",
			input: texlog.Diagnostic{
				Severity: texlog.SeverityError,
				Package:  "fontspec",
				Message:  `The font "Libertinus Serif" cannot be found.`,
			},
			wantCode: "E0201",
			wantHelp: "[fonts].dirs",
		},
		{
			name: "E0202 LuaTeX directlua error",
			input: texlog.Diagnostic{
				Severity: texlog.SeverityError,
				Package:  "luatex",
				Message:  `LuaTeX error [\directlua]:4: attempt to index a nil value (global 'foo')`,
			},
			wantCode: "E0202",
			wantHelp: "Lua",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := diagnostics.Translate(tc.input)
			if got.Code != tc.wantCode {
				t.Fatalf("Code = %q, want %q", got.Code, tc.wantCode)
			}
			if tc.wantTitle != "" && !strings.Contains(strings.ToLower(got.Title), strings.ToLower(tc.wantTitle)) {
				t.Fatalf("Title = %q, want substring %q", got.Title, tc.wantTitle)
			}
			if tc.wantHelp != "" && !strings.Contains(got.Help, tc.wantHelp) {
				t.Fatalf("Help = %q, want substring %q", got.Help, tc.wantHelp)
			}
		})
	}
}

func TestCatalogFromDomainErrorsE0301ToE0505(t *testing.T) {
	cases := []struct {
		err      error
		wantCode string
	}{
		{err: fmt.Errorf("pkg pgf: %w", manifest.ErrOffline), wantCode: "E0301"},
		{err: fmt.Errorf("missing.sty: %w", manifest.ErrUnresolvablePkg), wantCode: "E0302"},
		{err: fmt.Errorf("pgf: %w", manifest.ErrFrozenLockfile), wantCode: "E0303"},
		{err: fmt.Errorf("6 passes: %w", manifest.ErrNonConvergence), wantCode: "E0401"},
		{err: fmt.Errorf("main.aux: %w", manifest.ErrOscillation), wantCode: "E0402"},
		{err: fmt.Errorf("download: %w", manifest.ErrBootstrap), wantCode: "E0501"},
		{err: fmt.Errorf("sha256: %w", manifest.ErrChecksumMismatch), wantCode: "E0502"},
		{err: fmt.Errorf("zip-slip: %w", manifest.ErrPathTraversal), wantCode: "E0503"},
	}

	for _, tc := range cases {
		d := diagnostics.FromError(tc.err)
		if d.Code != tc.wantCode {
			t.Fatalf("FromError(%v).Code = %q, want %q", tc.err, d.Code, tc.wantCode)
		}
		if d.Help == "" || d.Title == "" {
			t.Fatalf("expected non-empty title and help for %s: %+v", tc.wantCode, d)
		}
	}
}
