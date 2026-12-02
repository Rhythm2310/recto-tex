package texlog_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Rhythm2310/recto-tex/pkg/texlog"
)

func TestParseLogFixtures(t *testing.T) {
	fixturesDir := filepath.Join("..", "..", "testdata", "logs")

	tests := []struct {
		file            string
		wantFatal       bool
		wantPages       int
		wantBoxWarnings int
		wantErrors      int
		wantFirstFile   string
		wantFirstLine   int
		wantFirstPkg    string
		wantMsgSub      string
		wantMissingKind texlog.MissingKind
		wantMissingTgt  string
		wantRerunSub    string
	}{
		{
			file:          "01_clean_build.log",
			wantFatal:     false,
			wantPages:     12,
			wantErrors:    0,
		},
		{
			file:          "02_undefined_control_sequence.log",
			wantFatal:     true,
			wantErrors:    1,
			wantFirstFile: "./chapters/introduction.tex",
			wantFirstLine: 24,
			wantMsgSub:    "Undefined control sequence",
		},
		{
			file:          "03_classic_missing_dollar.log",
			wantFatal:     true,
			wantErrors:    1,
			wantFirstFile: "./sections/math.tex",
			wantFirstLine: 15,
			wantMsgSub:    "Missing $ inserted",
		},
		{
			file:          "04_wrapped_79col_utf8_path.log",
			wantFatal:     true,
			wantErrors:    1,
			wantFirstFile: "./chapters/very-long-directory-name-for-testing-wrapping-across-column-79/section.tex",
			wantFirstLine: 7,
			wantMsgSub:    "Undefined control sequence",
		},
		{
			file:            "05_missing_sty_package.log",
			wantFatal:       true,
			wantErrors:      1,
			wantFirstFile:   "./main.tex",
			wantFirstLine:   5,
			wantMsgSub:      "File `tikz.sty' not found",
			wantMissingKind: texlog.MissingFile,
			wantMissingTgt:  "tikz.sty",
		},
		{
			file:            "06_missing_cls_file.log",
			wantFatal:       true,
			wantErrors:      1,
			wantFirstFile:   "./main.tex",
			wantFirstLine:   1,
			wantMsgSub:      "File `scrartcl.cls' not found",
			wantMissingKind: texlog.MissingFile,
			wantMissingTgt:  "scrartcl.cls",
		},
		{
			file:            "07_missing_font_fontspec.log",
			wantFatal:       true,
			wantErrors:      1,
			wantFirstFile:   "./main.tex",
			wantFirstLine:   8,
			wantFirstPkg:    "fontspec",
			wantMsgSub:      `The font "Libertinus Serif" cannot be found`,
			wantMissingKind: texlog.MissingFont,
			wantMissingTgt:  "Libertinus Serif",
		},
		{
			file:            "08_missing_font_luaotfload.log",
			wantFatal:       true,
			wantErrors:      1,
			wantFirstFile:   "./main.tex",
			wantFirstLine:   11,
			wantMsgSub:      "not loadable",
			wantMissingKind: texlog.MissingFont,
			wantMissingTgt:  "FiraSans-Regular.otf",
		},
		{
			file:          "09_directlua_stacktrace.log",
			wantFatal:     true,
			wantErrors:    1,
			wantFirstFile: "./main.tex",
			wantFirstLine: 14,
			wantMsgSub:    "attempt to index a nil value",
		},
		{
			file:          "10_mismatched_begin_end.log",
			wantFatal:     true,
			wantErrors:    1,
			wantFirstFile: "./main.tex",
			wantFirstLine: 22,
			wantMsgSub:    `\begin{align} on input line 18 ended by \end{equation}`,
		},
		{
			file:          "11_file_ended_scanning.log",
			wantFatal:     true,
			wantErrors:    1,
			wantFirstFile: "./main.tex",
			wantMsgSub:    `File ended while scanning use of \textbf`,
		},
		{
			file:          "12_extra_brace_and_tab.log",
			wantFatal:     true,
			wantErrors:    2,
			wantFirstFile: "./main.tex",
			wantFirstLine: 10,
			wantMsgSub:    "Extra }, or forgotten $",
		},
		{
			file:          "13_undefined_environment.log",
			wantFatal:     true,
			wantErrors:    1,
			wantFirstFile: "./main.tex",
			wantFirstLine: 19,
			wantMsgSub:    "Environment tikzpicture undefined",
		},
		{
			file:         "14_biblatex_rerun_warnings.log",
			wantFatal:    false,
			wantPages:    3,
			wantErrors:   0,
			wantRerunSub: "Biber",
		},
		{
			file:            "15_box_warnings_flood.log",
			wantFatal:       false,
			wantPages:       2,
			wantBoxWarnings: 3,
			wantErrors:      0,
		},
		{
			file:            "16_cant_find_file_plain.log",
			wantFatal:       true,
			wantErrors:      1,
			wantFirstFile:   "./main.tex",
			wantFirstLine:   9,
			wantMsgSub:      "chapters/missing.tex",
			wantMissingKind: texlog.MissingFile,
			wantMissingTgt:  "chapters/missing.tex",
		},
	}

	for _, tc := range tests {
		t.Run(tc.file, func(t *testing.T) {
			p := filepath.Join(fixturesDir, tc.file)
			// #nosec G304 -- reading static testdata fixture.
			data, err := os.ReadFile(filepath.Clean(p))
			if err != nil {
				t.Fatalf("read fixture %s: %v", tc.file, err)
			}

			res, err := texlog.Parse(bytes.NewReader(data))
			if err != nil {
				t.Fatalf("Parse() error: %v", err)
			}

			if res.Fatal != tc.wantFatal {
				t.Fatalf("Fatal = %v, want %v", res.Fatal, tc.wantFatal)
			}
			if res.PageCount != tc.wantPages {
				t.Fatalf("PageCount = %d, want %d", res.PageCount, tc.wantPages)
			}
			if res.BoxWarningCount != tc.wantBoxWarnings {
				t.Fatalf("BoxWarningCount = %d, want %d", res.BoxWarningCount, tc.wantBoxWarnings)
			}

			var errDiags []texlog.Diagnostic
			for _, d := range res.Diagnostics {
				if d.Severity == texlog.SeverityError {
					errDiags = append(errDiags, d)
				}
			}
			if len(errDiags) != tc.wantErrors {
				t.Fatalf("error count = %d, want %d (diags=%+v)", len(errDiags), tc.wantErrors, errDiags)
			}
			if tc.wantErrors > 0 {
				first := errDiags[0]
				if tc.wantFirstFile != "" && first.Span.File != tc.wantFirstFile {
					t.Fatalf("first error file = %q, want %q", first.Span.File, tc.wantFirstFile)
				}
				if tc.wantFirstLine > 0 && first.Span.Line != tc.wantFirstLine {
					t.Fatalf("first error line = %d, want %d", first.Span.Line, tc.wantFirstLine)
				}
				if tc.wantFirstPkg != "" && first.Package != tc.wantFirstPkg {
					t.Fatalf("first error package = %q, want %q", first.Package, tc.wantFirstPkg)
				}
				if tc.wantMsgSub != "" && !strings.Contains(first.Message, tc.wantMsgSub) {
					t.Fatalf("first error message %q does not contain %q", first.Message, tc.wantMsgSub)
				}
			}
			if tc.wantMissingTgt != "" {
				found := false
				for _, m := range res.Missing {
					if m.Kind == tc.wantMissingKind && m.Target == tc.wantMissingTgt {
						found = true
						break
					}
				}
				if !found {
					t.Fatalf("expected missing (%s, %q) in %+v", tc.wantMissingKind, tc.wantMissingTgt, res.Missing)
				}
			}
			if tc.wantRerunSub != "" {
				joined := strings.Join(res.RerunHints, "\n")
				if !strings.Contains(joined, tc.wantRerunSub) {
					t.Fatalf("expected rerun hint containing %q, got %v", tc.wantRerunSub, res.RerunHints)
				}
			}
		})
	}
}

func FuzzParseLog(f *testing.F) {
	f.Add([]byte("This is LuaHBTeX\n(./main.tex\n! Undefined control sequence.\nl.1 \\foo\n"))
	f.Add([]byte("(./a.tex (see transcript)\n./a.tex:3: Missing $ inserted.\n"))
	f.Add([]byte(strings.Repeat("(", 500) + strings.Repeat("x", 79) + "\n! LuaTeX error [\\directlua]:1: boom\n"))
	f.Fuzz(func(_ *testing.T, data []byte) {
		_, _ = texlog.Parse(bytes.NewReader(data))
	})
}
