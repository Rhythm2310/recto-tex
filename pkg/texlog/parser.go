package texlog

import (
	"bytes"
	"io"
	"strconv"
	"strings"
)

type parseState int

const (
	stateIdle parseState = iota
	stateErrorBody
	statePackageErrorBody
	stateLuaTraceBody
	stateContextAfter
	stateWarningBody
)

var rerunSignatures = []string{
	"Label(s) may have changed",
	"Rerun to get cross-references right",
	"Rerun to get outlines right",
	"Rerun to get citations correct",
	"Table widths have changed",
	"Please (re)run Biber",
	"There were undefined references",
}

// ParseBytes runs the three-pass TeX log parser over raw log bytes.
func ParseBytes(data []byte) (ParseResult, error) {
	return Parse(bytes.NewReader(data))
}

// Parse runs Pass A (line unwrapping), Pass B (paren-balanced file stack),
// and Pass C (finite-state machine) over r.
func Parse(r io.Reader) (ParseResult, error) {
	lines, truncated, err := UnwrapLines(r)
	if err != nil {
		return ParseResult{Truncated: truncated}, err
	}

	res := ParseResult{
		Truncated: truncated,
	}
	fs := NewFileStack()
	state := stateIdle
	var active *Diagnostic
	seenMissing := make(map[string]bool)
	seenRerun := make(map[string]bool)
	hasError := false

	addMissing := func(m MissingResource) {
		key := string(m.Kind) + ":" + m.Target
		if m.Target == "" || seenMissing[key] {
			return
		}
		seenMissing[key] = true
		res.Missing = append(res.Missing, m)
	}

	addRerunHint := func(msg string) {
		for _, sig := range rerunSignatures {
			if strings.Contains(msg, sig) && !seenRerun[sig] {
				seenRerun[sig] = true
				res.RerunHints = append(res.RerunHints, strings.TrimSpace(msg))
			}
		}
	}

	flushActive := func() {
		if active == nil {
			return
		}
		if active.Severity == SeverityError {
			hasError = true
			res.Fatal = true
			extractMissingFromDiagnostic(*active, addMissing)
		} else if active.Severity == SeverityWarning {
			addRerunHint(active.Message)
		}
		res.Diagnostics = append(res.Diagnostics, *active)
		active = nil
	}

	for i := 0; i < len(lines); i++ {
		line := lines[i]

		// Always keep Pass B file stack synchronized outside active error context captures.
		if state == stateIdle || state == stateWarningBody {
			fs.FeedLine(line)
		}

		// Extract page count from Output written line regardless of state.
		if pages, ok := parseOutputWrittenPages(line); ok {
			res.PageCount = pages
		}

		// Extract luaotfload missing font line before fatal Font not loadable line.
		if target, ok := parseLuaotfloadNotFound(line); ok {
			addMissing(MissingResource{Kind: MissingFont, Target: target, RawMessage: line})
		}
		if target, ok := parseMktextfm(line); ok {
			addMissing(MissingResource{Kind: MissingFile, Target: target, RawMessage: line})
		}

		switch state {
		case stateContextAfter:
			if active != nil {
				active.TeXAfter = strings.TrimSpace(line)
				flushActive()
			}
			state = stateIdle
			continue

		case stateWarningBody:
			if active != nil && isWarningContinuation(line, active.Package) {
				trimmed := trimPackageContinuation(line, active.Package)
				if trimmed != "" {
					active.Message = strings.TrimSpace(active.Message + " " + trimmed)
				}
				continue
			}
			flushActive()
			state = stateIdle
			i-- // Re-evaluate current line in stateIdle.
			continue

		case stateLuaTraceBody:
			if lineNum, before, ok := parseLineContext(line); ok && active != nil {
				active.Span.Line = lineNum
				active.TeXBefore = before
				state = stateContextAfter
				continue
			}
			if strings.HasPrefix(line, "stack traceback:") || strings.HasPrefix(line, "\t") || strings.HasPrefix(line, "    ") {
				if active != nil {
					if active.Note == "" {
						active.Note = strings.TrimSpace(line)
					} else {
						active.Note += "\n" + strings.TrimSpace(line)
					}
				}
				continue
			}
			flushActive()
			state = stateIdle
			i--
			continue

		case stateErrorBody, statePackageErrorBody:
			if lineNum, before, ok := parseLineContext(line); ok && active != nil {
				active.Span.Line = lineNum
				active.TeXBefore = before
				state = stateContextAfter
				continue
			}
			if state == statePackageErrorBody && active != nil && isPackageContinuation(line, active.Package) {
				trimmed := trimPackageContinuation(line, active.Package)
				if trimmed != "" {
					active.Message = strings.TrimSpace(active.Message + " " + trimmed)
				}
				continue
			}
			if isFatalSummaryLine(line) || isNewErrorHeader(line) {
				flushActive()
				state = stateIdle
				i--
				continue
			}
			continue
		}

		// stateIdle transitions:
		if isFatalSummaryLine(line) {
			res.Fatal = true
			if strings.Contains(line, "Emergency stop") && !hasError {
				res.Diagnostics = append(res.Diagnostics, Diagnostic{
					Severity: SeverityError,
					Title:    "Emergency stop",
					Message:  strings.TrimPrefix(line, "! "),
					Span:     Span{File: fs.CurrentFile()},
				})
				hasError = true
			}
			continue
		}

		if box, ok := parseBoxWarning(line, fs.CurrentFile()); ok {
			res.BoxWarningCount++
			res.Diagnostics = append(res.Diagnostics, box)
			continue
		}

		if pkg, msg, lineNum, ok := parseWarningHeader(line); ok {
			d := Diagnostic{
				Severity: SeverityWarning,
				Package:  pkg,
				Title:    "LaTeX warning",
				Message:  msg,
				Span:     Span{File: fs.CurrentFile(), Line: lineNum},
			}
			active = &d
			state = stateWarningBody
			continue
		}

		if strings.HasPrefix(line, "! LuaTeX error") || strings.HasPrefix(line, `[\directlua]:`) {
			d := Diagnostic{
				Severity: SeverityError,
				Package:  "luatex",
				Title:    "LuaTeX runtime error",
				Message:  strings.TrimPrefix(line, "! "),
				Span:     Span{File: fs.CurrentFile()},
			}
			active = &d
			state = stateLuaTraceBody
			continue
		}

		if pkg, msg, ok := parsePackageOrClassError(line); ok {
			d := Diagnostic{
				Severity: SeverityError,
				Package:  pkg,
				Title:    msg,
				Message:  msg,
				Span:     Span{File: fs.CurrentFile()},
			}
			active = &d
			state = statePackageErrorBody
			continue
		}

		if file, lineNum, msg, ok := parseFileLinePrefix(line); ok && !strings.HasPrefix(file, `[\directlua]`) {
			pkg := ""
			if p, pmsg, pok := parsePackageOrClassError("! " + msg); pok {
				pkg = p
				msg = pmsg
			}
			d := Diagnostic{
				Severity: SeverityError,
				Package:  pkg,
				Title:    msg,
				Message:  msg,
				Span:     Span{File: normalizeLogPath(file), Line: lineNum},
			}
			active = &d
			if pkg != "" {
				state = statePackageErrorBody
			} else {
				state = stateErrorBody
			}
			continue
		}

		if strings.HasPrefix(line, "! ") {
			msg := strings.TrimPrefix(line, "! ")
			d := Diagnostic{
				Severity: SeverityError,
				Title:    msg,
				Message:  msg,
				Span:     Span{File: fs.CurrentFile()},
			}
			active = &d
			state = stateErrorBody
			continue
		}
	}

	flushActive()
	return res, nil
}

func isFatalSummaryLine(line string) bool {
	return strings.HasPrefix(line, "!  ==> Fatal error occurred") ||
		strings.HasPrefix(line, "! ==> Fatal error occurred") ||
		strings.HasPrefix(line, "! Emergency stop.")
}

func isNewErrorHeader(line string) bool {
	if strings.HasPrefix(line, "! ") {
		return true
	}
	if _, _, _, ok := parseFileLinePrefix(line); ok {
		return true
	}
	return false
}

func parsePackageOrClassError(line string) (pkg, msg string, ok bool) {
	for _, prefix := range []string{"! Package ", "! Class "} {
		if !strings.HasPrefix(line, prefix) {
			continue
		}
		rest := strings.TrimPrefix(line, prefix)
		const marker = " Error: "
		idx := strings.Index(rest, marker)
		if idx <= 0 {
			continue
		}
		return rest[:idx], strings.TrimSpace(rest[idx+len(marker):]), true
	}
	return "", "", false
}

func parseWarningHeader(line string) (pkg, msg string, lineNum int, ok bool) {
	switch {
	case strings.HasPrefix(line, "LaTeX Warning: "):
		msg = strings.TrimPrefix(line, "LaTeX Warning: ")
		ok = true
	case strings.HasPrefix(line, "LaTeX Font Warning: "):
		pkg = "font"
		msg = strings.TrimPrefix(line, "LaTeX Font Warning: ")
		ok = true
	case strings.HasPrefix(line, "Package "):
		rest := strings.TrimPrefix(line, "Package ")
		const marker = " Warning: "
		idx := strings.Index(rest, marker)
		if idx > 0 {
			pkg = rest[:idx]
			msg = strings.TrimSpace(rest[idx+len(marker):])
			ok = true
		}
	case strings.HasPrefix(line, "Class "):
		rest := strings.TrimPrefix(line, "Class ")
		const marker = " Warning: "
		idx := strings.Index(rest, marker)
		if idx > 0 {
			pkg = rest[:idx]
			msg = strings.TrimSpace(rest[idx+len(marker):])
			ok = true
		}
	}
	if !ok {
		return "", "", 0, false
	}
	lineNum = extractInputLineNumber(msg)
	return pkg, msg, lineNum, true
}

func isPackageContinuation(line, pkg string) bool {
	if pkg == "" {
		return false
	}
	return strings.HasPrefix(line, "("+pkg+")")
}

func isWarningContinuation(line, pkg string) bool {
	if strings.TrimSpace(line) == "" {
		return false
	}
	if pkg != "" && strings.HasPrefix(line, "("+pkg+")") {
		return true
	}
	return strings.HasPrefix(line, "               ") || strings.HasPrefix(line, "\t")
}

func trimPackageContinuation(line, pkg string) string {
	if pkg != "" && strings.HasPrefix(line, "("+pkg+")") {
		return strings.TrimSpace(strings.TrimPrefix(line, "("+pkg+")"))
	}
	return strings.TrimSpace(line)
}

func parseLineContext(line string) (lineNum int, before string, ok bool) {
	if !strings.HasPrefix(line, "l.") {
		return 0, "", false
	}
	rest := line[2:]
	i := 0
	for i < len(rest) && rest[i] >= '0' && rest[i] <= '9' {
		i++
	}
	if i == 0 || i >= len(rest) || rest[i] != ' ' {
		return 0, "", false
	}
	n, err := strconv.Atoi(rest[:i])
	if err != nil || n <= 0 {
		return 0, "", false
	}
	return n, rest[i+1:], true
}

func parseBoxWarning(line, currentFile string) (Diagnostic, bool) {
	prefixes := []string{
		`Overfull \hbox`,
		`Underfull \hbox`,
		`Overfull \vbox`,
		`Underfull \vbox`,
	}
	matched := false
	for _, p := range prefixes {
		if strings.HasPrefix(line, p) {
			matched = true
			break
		}
	}
	if !matched {
		return Diagnostic{}, false
	}

	d := Diagnostic{
		Severity: SeverityBoxWarning,
		Title:    "TeX box warning",
		Message:  strings.TrimSpace(line),
		Span: Span{
			File: currentFile,
			Line: extractBoxLineNumber(line),
		},
	}

	if idx := strings.Index(line, "pt too wide"); idx > 0 {
		start := strings.LastIndexByte(line[:idx], '(')
		if start >= 0 {
			if pt, err := strconv.ParseFloat(strings.TrimSpace(line[start+1:idx]), 64); err == nil {
				d.OverfullPt = pt
			}
		}
	}
	if idx := strings.Index(line, "badness "); idx >= 0 {
		rest := line[idx+len("badness "):]
		end := strings.IndexAny(rest, ") ")
		if end > 0 {
			rest = rest[:end]
		}
		if b, err := strconv.Atoi(rest); err == nil {
			d.Badness = b
		}
	}
	return d, true
}

func extractBoxLineNumber(line string) int {
	if idx := strings.Index(line, "at lines "); idx >= 0 {
		rest := line[idx+len("at lines "):]
		return parseLeadingInt(rest)
	}
	if idx := strings.Index(line, "at line "); idx >= 0 {
		rest := line[idx+len("at line "):]
		return parseLeadingInt(rest)
	}
	return extractInputLineNumber(line)
}

func extractInputLineNumber(msg string) int {
	const marker = "on input line "
	idx := strings.Index(msg, marker)
	if idx < 0 {
		return 0
	}
	return parseLeadingInt(msg[idx+len(marker):])
}

func parseLeadingInt(s string) int {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == 0 {
		return 0
	}
	n, err := strconv.Atoi(s[:i])
	if err != nil {
		return 0
	}
	return n
}

func parseOutputWrittenPages(line string) (int, bool) {
	if !strings.HasPrefix(line, "Output written on ") {
		return 0, false
	}
	open := strings.LastIndexByte(line, '(')
	if open < 0 {
		return 0, false
	}
	pages := parseLeadingInt(line[open+1:])
	if pages <= 0 {
		return 0, false
	}
	return pages, true
}

func parseLuaotfloadNotFound(line string) (string, bool) {
	const marker = "luaotfload | db : Font not found: "
	idx := strings.Index(line, marker)
	if idx < 0 {
		return "", false
	}
	target := strings.TrimSpace(line[idx+len(marker):])
	return target, target != ""
}

func parseMktextfm(line string) (string, bool) {
	const marker = "kpathsea: Running mktextfm "
	idx := strings.Index(line, marker)
	if idx < 0 {
		return "", false
	}
	target := strings.TrimSpace(line[idx+len(marker):])
	if target == "" {
		return "", false
	}
	if !strings.HasSuffix(target, ".tfm") {
		target += ".tfm"
	}
	return target, true
}

func extractMissingFromDiagnostic(d Diagnostic, emit func(MissingResource)) {
	msg := d.Message

	// TeX file missing signatures (SPEC.md §4.1)
	for _, prefix := range []string{
		"File `",
		"File '",
		"I can't find file `",
		"I can't find file '",
		"Cannot find `",
		"Cannot find '",
	} {
		if idx := strings.Index(msg, prefix); idx >= 0 {
			rest := msg[idx+len(prefix):]
			if end := strings.IndexAny(rest, "'`"); end > 0 {
				emit(MissingResource{
					Kind:       MissingFile,
					Target:     rest[:end],
					RawMessage: msg,
				})
				return
			}
		}
	}

	// fontspec missing font signature
	if idx := strings.Index(msg, `The font "`); idx >= 0 {
		rest := msg[idx+len(`The font "`):]
		if end := strings.IndexByte(rest, '"'); end > 0 {
			emit(MissingResource{
				Kind:       MissingFont,
				Target:     rest[:end],
				RawMessage: msg,
			})
			return
		}
	}

	// TeX engine metric data not found signature
	if strings.HasPrefix(msg, "Font ") && strings.Contains(msg, "not loadable: metric data not found") {
		if eqIdx := strings.IndexByte(msg, '='); eqIdx >= 0 {
			rest := msg[eqIdx+1:]
			for _, stop := range []string{" at ", " not loadable"} {
				if sIdx := strings.Index(rest, stop); sIdx > 0 {
					rest = rest[:sIdx]
					break
				}
			}
			target := strings.TrimSpace(rest)
			if target != "" {
				emit(MissingResource{
					Kind:       MissingFont,
					Target:     target,
					RawMessage: msg,
				})
			}
		}
	}
}
