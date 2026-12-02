package diagnostics

import (
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/Rhythm2310/recto-tex/pkg/texlog"
)

// SourceLine represents a single expanded source line in a diagnostic snippet.
type SourceLine struct {
	Number int
	Text   string
}

// SourceSnippet holds +/-2 lines of context and aligned caret span coordinates.
type SourceSnippet struct {
	Lines                []SourceLine
	TargetLine           int
	Column               int
	Length               int
	CaretLabel           string
	ExpandedMacroContext bool
}

// LoadContext reads lines [max(1, L-2) .. min(EOF, L+2)] from d.Span.File
// relative to projectRoot, expands tabs to 4 spaces, and aligns the caret.
func LoadContext(projectRoot string, d texlog.Diagnostic) SourceSnippet {
	if d.Span.File != "" && d.Span.Line > 0 {
		resolved := resolveSourcePath(projectRoot, d.Span.File)
		// #nosec G304 -- reading user source file referenced by TeX diagnostic span.
		if raw, err := os.ReadFile(filepath.Clean(resolved)); err == nil {
			normalized := strings.ReplaceAll(string(raw), "\r\n", "\n")
			allLines := strings.Split(normalized, "\n")
			if len(allLines) > 0 && allLines[len(allLines)-1] == "" {
				allLines = allLines[:len(allLines)-1]
			}
			if d.Span.Line <= len(allLines) {
				start := d.Span.Line - 2
				if start < 1 {
					start = 1
				}
				end := d.Span.Line + 2
				if end > len(allLines) {
					end = len(allLines)
				}
				lines := make([]SourceLine, 0, end-start+1)
				for ln := start; ln <= end; ln++ {
					lines = append(lines, SourceLine{
						Number: ln,
						Text:   expandTabs(allLines[ln-1]),
					})
				}
				targetText := expandTabs(allLines[d.Span.Line-1])
				col, length, label := computeCaret(targetText, d)
				return SourceSnippet{
					Lines:      lines,
					TargetLine: d.Span.Line,
					Column:     col,
					Length:     length,
					CaretLabel: label,
				}
			}
		}
	}

	// Fallback when source file is missing or line is outside file bounds.
	before := expandTabs(strings.TrimLeft(d.TeXBefore, "."))
	after := expandTabs(d.TeXAfter)
	combined := before
	if after != "" {
		if combined != "" && !strings.HasSuffix(combined, " ") && !strings.HasPrefix(after, "{") && !strings.HasPrefix(after, " ") {
			combined += " "
		}
		combined += after
	}
	if combined == "" {
		return SourceSnippet{}
	}

	col, length, label := computeCaret(combined, d)
	lineNum := d.Span.Line
	if lineNum <= 0 {
		lineNum = 1
	}
	return SourceSnippet{
		Lines:                []SourceLine{{Number: lineNum, Text: combined}},
		TargetLine:           lineNum,
		Column:               col,
		Length:               length,
		CaretLabel:           label,
		ExpandedMacroContext: true,
	}
}

func resolveSourcePath(projectRoot, file string) string {
	cleaned := filepath.FromSlash(file)
	if filepath.IsAbs(cleaned) || projectRoot == "" {
		return filepath.Clean(cleaned)
	}
	return filepath.Join(projectRoot, cleaned)
}

func expandTabs(s string) string {
	return strings.ReplaceAll(s, "\t", "    ")
}

func computeCaret(lineText string, d texlog.Diagnostic) (col, length int, label string) {
	if d.Span.Column > 0 {
		length = d.Span.Length
		if length <= 0 {
			length = 1
		}
		return d.Span.Column, length, caretLabelForCode(d.Code)
	}

	before := expandTabs(strings.TrimLeft(d.TeXBefore, "."))
	if before == "" {
		return 0, 0, ""
	}
	idx := strings.Index(lineText, before)
	if idx < 0 {
		trimmedBefore := strings.TrimSpace(before)
		idx = strings.Index(lineText, trimmedBefore)
		if idx < 0 {
			return 1, 1, caretLabelForCode(d.Code)
		}
		before = trimmedBefore
	}

	endByte := idx + len(before)
	if d.Code == "E0101" {
		if macro := extractTrailingMacro(before); macro != "" && strings.HasSuffix(before, macro) {
			startByte := endByte - len(macro)
			return utf8.RuneCountInString(lineText[:startByte]) + 1, utf8.RuneCountInString(macro), "unknown command"
		}
	}

	if (d.Code == "E0103" || d.Code == "E0106") && endByte > idx {
		_, size := utf8.DecodeLastRuneInString(lineText[:endByte])
		if size > 0 {
			return utf8.RuneCountInString(lineText[:endByte-size]) + 1, 1, caretLabelForCode(d.Code)
		}
	}

	col = utf8.RuneCountInString(lineText[:endByte]) + 1
	maxCol := utf8.RuneCountInString(lineText)
	if maxCol > 0 && col > maxCol {
		col = maxCol
	}
	return col, 1, caretLabelForCode(d.Code)
}

func caretLabelForCode(code string) string {
	switch code {
	case "E0101":
		return "unknown command"
	case "E0102":
		return "math mode required here"
	case "E0103":
		return "unexpected closing delimiter"
	case "E0106":
		return "unescaped alignment tab"
	default:
		return ""
	}
}
