package diagnostics_test

import (
	"fmt"
	"testing"

	"github.com/Rhythm2310/recto-tex/internal/diagnostics"
	"github.com/Rhythm2310/recto-tex/pkg/texlog"
)

func TestFilterModesDefaultStrictVerboseAndQuiet(t *testing.T) {
	var all []texlog.Diagnostic
	all = append(all, texlog.Diagnostic{Severity: texlog.SeverityError, Message: "Undefined control sequence."})
	for i := 1; i <= 12; i++ {
		all = append(all, texlog.Diagnostic{Severity: texlog.SeverityWarning, Message: fmt.Sprintf("Warning %d", i)})
	}
	all = append(all,
		texlog.Diagnostic{Severity: texlog.SeverityBoxWarning, Message: "Overfull 0.4pt", OverfullPt: 0.4},
		texlog.Diagnostic{Severity: texlog.SeverityBoxWarning, Message: "Overfull 12.5pt", OverfullPt: 12.5},
		texlog.Diagnostic{Severity: texlog.SeverityBoxWarning, Message: "Underfull badness 10000", Badness: 10000},
	)

	res := texlog.ParseResult{
		Diagnostics:     all,
		BoxWarningCount: 3,
		Fatal:           true,
	}

	// Default mode: 1 error, 10 warnings (2 suppressed), 0 box warnings
	def := diagnostics.Filter(res, diagnostics.FilterOptions{})
	if len(def.Errors) != 1 || len(def.Warnings) != 10 || def.SuppressedWarnings != 2 || len(def.BoxWarnings) != 0 {
		t.Fatalf("unexpected default filter: errors=%d warnings=%d suppressed=%d box=%d",
			len(def.Errors), len(def.Warnings), def.SuppressedWarnings, len(def.BoxWarnings))
	}

	// Strict mode: surfaces >1.0pt and badness>=10000 box warnings and marks StrictFailed
	strict := diagnostics.Filter(res, diagnostics.FilterOptions{Strict: true})
	if len(strict.BoxWarnings) != 2 || !strict.StrictFailed {
		t.Fatalf("unexpected strict filter: box=%d strictFailed=%v", len(strict.BoxWarnings), strict.StrictFailed)
	}

	// Verbose mode: surfaces all 12 warnings and all 3 box warnings
	verb := diagnostics.Filter(res, diagnostics.FilterOptions{Verbose: true})
	if len(verb.Warnings) != 12 || verb.SuppressedWarnings != 0 || len(verb.BoxWarnings) != 3 {
		t.Fatalf("unexpected verbose filter: warnings=%d suppressed=%d box=%d",
			len(verb.Warnings), verb.SuppressedWarnings, len(verb.BoxWarnings))
	}

	// Quiet mode: only errors remain
	quiet := diagnostics.Filter(res, diagnostics.FilterOptions{Quiet: true})
	if len(quiet.Errors) != 1 || len(quiet.Warnings) != 0 || len(quiet.BoxWarnings) != 0 {
		t.Fatalf("unexpected quiet filter: errors=%d warnings=%d box=%d",
			len(quiet.Errors), len(quiet.Warnings), len(quiet.BoxWarnings))
	}
}
