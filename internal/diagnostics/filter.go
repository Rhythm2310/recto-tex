package diagnostics

import (
	"github.com/Rhythm2310/recto-tex/pkg/texlog"
)

const defaultWarningCap = 10

// FilterOptions configures warning and box-warning visibility.
type FilterOptions struct {
	Strict  bool
	Verbose bool
	Quiet   bool
}

// FilteredResult holds translated diagnostics partitioned by severity after
// applying noise-suppression rules.
type FilteredResult struct {
	Errors             []texlog.Diagnostic
	Warnings           []texlog.Diagnostic
	BoxWarnings        []texlog.Diagnostic
	SuppressedWarnings int
	StrictFailed       bool
}

// Filter translates diagnostics and applies default, --strict, --verbose, and
// --quiet rules per SPEC.md §5.3.
func Filter(res texlog.ParseResult, opts FilterOptions) FilteredResult {
	var out FilteredResult
	for _, raw := range res.Diagnostics {
		d := Translate(raw)
		switch d.Severity {
		case texlog.SeverityError:
			out.Errors = append(out.Errors, d)
		case texlog.SeverityWarning:
			if opts.Quiet {
				continue
			}
			if !opts.Verbose && !opts.Strict && len(out.Warnings) >= defaultWarningCap {
				out.SuppressedWarnings++
				continue
			}
			out.Warnings = append(out.Warnings, d)
		case texlog.SeverityBoxWarning:
			if opts.Quiet {
				continue
			}
			if opts.Verbose {
				out.BoxWarnings = append(out.BoxWarnings, d)
				continue
			}
			if opts.Strict && (d.OverfullPt > 1.0 || d.Badness >= 10000) {
				out.BoxWarnings = append(out.BoxWarnings, d)
			}
		}
	}

	if opts.Strict && (len(out.Warnings) > 0 || len(out.BoxWarnings) > 0) {
		out.StrictFailed = true
	}
	return out
}
