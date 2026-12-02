// Package texlog implements a deterministic three-pass finite-state machine
// parser for LuaLaTeX, BibTeX, Biber, and MakeIndex transcript logs.
package texlog

// Severity classifies diagnostic importance.
type Severity string

const (
	SeverityError      Severity = "error"
	SeverityWarning    Severity = "warning"
	SeverityBoxWarning Severity = "box_warning"
	SeverityInfo       Severity = "info"
)

// MissingKind identifies the category of an unresolved dependency.
type MissingKind string

const (
	MissingFile   MissingKind = "file"
	MissingFont   MissingKind = "font"
	MissingBinary MissingKind = "binary"
)

// Span locates a diagnostic within a source file using 1-based line and column.
type Span struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Column int    `json:"column"`
	Length int    `json:"length"`
}

// MissingResource records a missing .sty/.cls/file, font, or external binary.
type MissingResource struct {
	Kind       MissingKind `json:"kind"`
	Target     string      `json:"target"`
	RawMessage string      `json:"raw_message"`
}

// Diagnostic represents a structured TeX, Lua, font, or box diagnostic.
type Diagnostic struct {
	Code      string   `json:"code"`
	Severity  Severity `json:"severity"`
	Title     string   `json:"title"`
	Message   string   `json:"message"`
	Package   string   `json:"package,omitempty"`
	Span      Span     `json:"span"`
	TeXBefore string   `json:"tex_before,omitempty"`
	TeXAfter  string   `json:"tex_after,omitempty"`
	Note      string   `json:"note,omitempty"`
	Help      string   `json:"help,omitempty"`
	Badness   int      `json:"badness,omitempty"`
	OverfullPt float64 `json:"overfull_pt,omitempty"`
}

// ParseResult summarizes all diagnostics, missing resources, rerun hints, and
// page metrics extracted from a transcript log.
type ParseResult struct {
	Diagnostics     []Diagnostic      `json:"diagnostics"`
	Missing         []MissingResource `json:"missing,omitempty"`
	RerunHints      []string          `json:"rerun_hints,omitempty"`
	PageCount       int               `json:"page_count"`
	BoxWarningCount int               `json:"box_warning_count"`
	Fatal           bool              `json:"fatal"`
	Truncated       bool              `json:"truncated,omitempty"`
}
