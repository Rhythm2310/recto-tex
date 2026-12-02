package texlog_test

import (
	"testing"

	"github.com/Rhythm2310/recto-tex/pkg/texlog"
)

func TestFileStackTracksNestedFilesAndIgnoresNonFileParens(t *testing.T) {
	fs := texlog.NewFileStack()

	fs.FeedLine(`(./main.tex`)
	if got := fs.CurrentFile(); got != "./main.tex" {
		t.Fatalf("after main open: got %q, want ./main.tex", got)
	}

	fs.FeedLine(`(/usr/local/texlive/texmf-dist/tex/latex/base/article.cls`)
	if got := fs.CurrentFile(); got != "/usr/local/texlive/texmf-dist/tex/latex/base/article.cls" {
		t.Fatalf("after cls open: got %q", got)
	}

	// Non-file parens inside prose or font notices must not corrupt stack.
	fs.FeedLine(`LaTeX Font Info:    (Font)              checking size (12pt) now.`)
	fs.FeedLine(`(./chapters/intro.tex (see the transcript file for details)`)
	if got := fs.CurrentFile(); got != "./chapters/intro.tex" {
		t.Fatalf("expected ./chapters/intro.tex on top after non-file parens, got %q", got)
	}

	// Closing intro.tex and article.cls returns to main.tex.
	fs.FeedLine(`) )`)
	if got := fs.CurrentFile(); got != "./main.tex" {
		t.Fatalf("expected ./main.tex after popping intro.tex and article.cls, got %q", got)
	}

	// Quoted path with spaces and Windows path.
	fs.FeedLine(`("chapters/my section.tex"`)
	if got := fs.CurrentFile(); got != "chapters/my section.tex" {
		t.Fatalf("expected quoted path with spaces, got %q", got)
	}
	fs.FeedLine(`) (C:\Users\Alice\paper\sec.tex`)
	if got := fs.CurrentFile(); got != "C:/Users/Alice/paper/sec.tex" {
		t.Fatalf("expected normalized Windows path, got %q", got)
	}
}
