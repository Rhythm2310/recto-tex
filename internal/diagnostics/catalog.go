// Package diagnostics translates parsed TeX/Lua/tool diagnostics into
// human-readable error codes, source-context snippets, and terminal/JSON output.
package diagnostics

import (
	"errors"
	"fmt"
	"strings"

	"github.com/Rhythm2310/recto-tex/pkg/manifest"
	"github.com/Rhythm2310/recto-tex/pkg/texlog"
)

var commonMacros = []string{
	`\textbf`, `\textit`, `\section`, `\subsection`, `\subsubsection`,
	`\begin`, `\end`, `\frac`, `\emph`, `\cite`, `\ref`, `\label`,
	`\usepackage`, `\includegraphics`, `\caption`, `\centering`,
	`\item`, `\texttt`, `\textrm`, `\textsc`, `\title`, `\author`,
}

var environmentPackages = map[string]string{
	"align":       "amsmath",
	"align*":      "amsmath",
	"gather":      "amsmath",
	"multline":    "amsmath",
	"equation*":   "amsmath",
	"tikzpicture": "tikz",
	"axis":        "pgfplots",
	"lstlisting":  "listings",
	"minted":      "minted",
	"algorithm":   "algorithm2e",
	"proof":       "amsthm",
	"theorem":     "amsthm",
	"tabularx":    "tabularx",
	"longtable":   "longtable",
	"mdframed":    "mdframed",
	"tcolorbox":   "tcolorbox",
}

// TranslateAll applies Translate across a slice of diagnostics.
func TranslateAll(diags []texlog.Diagnostic) []texlog.Diagnostic {
	out := make([]texlog.Diagnostic, len(diags))
	for i, d := range diags {
		out[i] = Translate(d)
	}
	return out
}

// Translate enriches a raw texlog.Diagnostic with a catalog code, plain-English
// title, explanatory note, and actionable help hint per SPEC.md §5.4.
func Translate(d texlog.Diagnostic) texlog.Diagnostic {
	if d.Severity == texlog.SeverityBoxWarning {
		if d.Code == "" {
			d.Code = "W0100"
		}
		return d
	}
	if d.Severity == texlog.SeverityWarning {
		if d.Code == "" {
			d.Code = "W0101"
		}
		return d
	}

	msg := d.Message
	switch {
	case strings.Contains(msg, "Undefined control sequence"):
		d.Code = "E0101"
		macro := extractTrailingMacro(d.TeXBefore)
		if macro != "" {
			d.Title = fmt.Sprintf("undefined control sequence `%s`", macro)
		} else {
			d.Title = "undefined control sequence"
		}
		d.Note = "LuaLaTeX encountered a macro that is neither built-in nor defined by any loaded package."
		if suggestion := closestMacro(macro); suggestion != "" {
			d.Help = fmt.Sprintf("did you mean `%s`?", suggestion)
		} else {
			d.Help = "check the macro spelling or load the package that defines it with \\usepackage{...}."
		}

	case strings.Contains(msg, "Missing $ inserted"):
		d.Code = "E0102"
		d.Title = "math-mode token used in text mode"
		d.Note = "TeX encountered a math symbol or subscript/superscript (`_`, `^`, `\\alpha`, etc.) outside math mode."
		d.Help = `wrap the mathematical expression in $...$ or escape literal underscores/carets as \_ or \^.`

	case strings.Contains(msg, "Extra }, or forgotten $") || strings.Contains(msg, "Too many }'s"):
		d.Code = "E0103"
		d.Title = "unbalanced closing brace or math delimiter"
		d.Note = "TeX found a closing `}` that has no matching opening `{` or `$`."
		d.Help = "remove the extra `}` or add the missing opening `{` / `$`."

	case strings.Contains(msg, "File ended while scanning use of"):
		d.Code = "E0104"
		macro := extractTrailingToken(msg, "File ended while scanning use of ")
		if macro != "" {
			d.Title = fmt.Sprintf("unclosed argument for `%s` reached end of file", macro)
			d.Help = fmt.Sprintf("check for a missing closing `}` in the arguments of %s.", macro)
		} else {
			d.Title = "unclosed group or argument reached end of file"
			d.Help = "check for an unclosed `{` or missing `\\end{...}` before the end of the file."
		}
		d.Note = "TeX reached the end of the input file while still scanning an argument or environment."

	case strings.Contains(msg, `\begin{`) && strings.Contains(msg, `ended by \end{`):
		d.Code = "E0105"
		beginEnv, openLine, endEnv := parseMismatchedEnv(msg)
		d.Title = fmt.Sprintf("mismatched environment `\\%s` / `\\end{%s}`", "begin{"+beginEnv+"}", endEnv)
		if beginEnv != "" && endEnv != "" {
			if openLine > 0 {
				d.Note = fmt.Sprintf("\\begin{%s} opened on line %d was closed by \\end{%s}.", beginEnv, openLine, endEnv)
			} else {
				d.Note = fmt.Sprintf("\\begin{%s} was closed by \\end{%s}.", beginEnv, endEnv)
			}
			d.Help = fmt.Sprintf("close `\\begin{%s}` with `\\end{%s}` (or change the opening tag).", beginEnv, beginEnv)
		} else {
			d.Help = "ensure every \\begin{env} is closed by a matching \\end{env}."
		}

	case strings.Contains(msg, "Misplaced alignment tab character &"):
		d.Code = "E0106"
		d.Title = "unescaped `&` alignment character outside table or align"
		d.Note = "`&` is reserved for column alignment inside environments such as `tabular` or `align`."
		d.Help = `escape a literal ampersand as \&.`

	case strings.Contains(msg, "Environment ") && strings.Contains(msg, " undefined"):
		d.Code = "E0107"
		envName := extractBetween(msg, "Environment ", " undefined")
		if envName != "" {
			d.Title = fmt.Sprintf("environment `%s` is undefined", envName)
		} else {
			d.Title = "undefined environment"
		}
		d.Note = "No loaded package or preamble definition provides this environment."
		if pkg, ok := environmentPackages[envName]; ok {
			d.Help = fmt.Sprintf("add \\usepackage{%s} to your preamble (or check spelling).", pkg)
		} else {
			d.Help = "check the environment name or load the package that defines it."
		}

	case d.Package == "fontspec" || strings.Contains(msg, `The font "`) || strings.Contains(msg, "not loadable: metric data not found"):
		d.Code = "E0201"
		d.Title = "OpenType/TrueType font could not be found"
		d.Note = "LuaTeX/fontspec could not locate the requested font in the TeX tree, system fonts, or project font directories."
		d.Help = "verify the font name, place .ttf/.otf files under [fonts].dirs in recto.toml, or install the CTAN font package."

	case d.Package == "luatex" || strings.Contains(msg, "LuaTeX error") || strings.Contains(msg, `[\directlua]`):
		d.Code = "E0202"
		d.Title = "Lua runtime error inside \\directlua or Lua script"
		if d.Note == "" {
			d.Note = "Embedded Lua code threw a runtime exception during compilation."
		}
		d.Help = "inspect the Lua chunk line number and stack traceback above to fix the nil/syntax error."

	default:
		if d.Code == "" {
			d.Code = "E0100"
		}
		if d.Title == "" {
			d.Title = msg
		}
	}

	return d
}

// FromError converts a typed Recto domain error into a cataloged Diagnostic.
func FromError(err error) texlog.Diagnostic {
	switch {
	case errors.Is(err, manifest.ErrOffline):
		return texlog.Diagnostic{
			Code:     "E0301",
			Severity: texlog.SeverityError,
			Title:    "missing package or toolchain in offline mode",
			Message:  err.Error(),
			Help:     "run `recto pkg install <pkg>` or rebuild without `--offline` when connected.",
		}
	case errors.Is(err, manifest.ErrUnresolvablePkg):
		return texlog.Diagnostic{
			Code:     "E0302",
			Severity: texlog.SeverityError,
			Title:    "package could not be resolved on CTAN",
			Message:  err.Error(),
			Help:     "check \\usepackage spelling or verify the local relative file path exists.",
		}
	case errors.Is(err, manifest.ErrFrozenLockfile):
		return texlog.Diagnostic{
			Code:     "E0303",
			Severity: texlog.SeverityError,
			Title:    "lockfile out of sync in frozen mode",
			Message:  err.Error(),
			Help:     "run `recto pkg sync` or rebuild without `--frozen` and commit the updated recto.lock.",
		}
	case errors.Is(err, manifest.ErrNonConvergence):
		return texlog.Diagnostic{
			Code:     "E0401",
			Severity: texlog.SeverityError,
			Title:    "document did not converge within max_passes",
			Message:  err.Error(),
			Help:     "check for unstable floats/tables or raise `build.max_passes` in recto.toml.",
		}
	case errors.Is(err, manifest.ErrOscillation):
		return texlog.Diagnostic{
			Code:     "E0402",
			Severity: texlog.SeverityError,
			Title:    "auxiliary state oscillation cycle detected",
			Message:  err.Error(),
			Help:     "check for page-boundary flip-flops (e.g., varioref, unstable longtable widths, or non-deterministic Lua).",
		}
	case errors.Is(err, manifest.ErrChecksumMismatch):
		return texlog.Diagnostic{
			Code:     "E0502",
			Severity: texlog.SeverityError,
			Title:    "TinyTeX archive SHA-256 checksum mismatch",
			Message:  err.Error(),
			Help:     "retry the download or run `recto doctor --fix` to clear cached download artifacts.",
		}
	case errors.Is(err, manifest.ErrPathTraversal):
		return texlog.Diagnostic{
			Code:     "E0503",
			Severity: texlog.SeverityError,
			Title:    "unsafe path traversal rejected during archive extraction",
			Message:  err.Error(),
			Help:     "verify the TinyTeX mirror or release tag is trusted and unmodified.",
		}
	case errors.Is(err, manifest.ErrBootstrap):
		return texlog.Diagnostic{
			Code:     "E0501",
			Severity: texlog.SeverityError,
			Title:    "TinyTeX toolchain bootstrap failed",
			Message:  err.Error(),
			Help:     "run `recto doctor --fix`, verify network/proxy settings, or pass `--use-system-tex`.",
		}
	default:
		return texlog.Diagnostic{
			Code:     "E0100",
			Severity: texlog.SeverityError,
			Title:    err.Error(),
			Message:  err.Error(),
		}
	}
}

func extractTrailingMacro(texBefore string) string {
	trimmed := strings.TrimSpace(texBefore)
	if trimmed == "" {
		return ""
	}
	idx := strings.LastIndexByte(trimmed, '\\')
	if idx < 0 {
		return ""
	}
	rest := trimmed[idx:]
	// Keep backslash + letters/star
	end := 1
	for end < len(rest) {
		c := rest[end]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '@' || c == '*' {
			end++
		} else {
			break
		}
	}
	if end <= 1 {
		return ""
	}
	return rest[:end]
}

var macroAliases = map[string]string{
	`\textbold`:    `\textbf`,
	`\textblod`:    `\textbf`,
	`\textitalic`:  `\textit`,
	`\textitalics`: `\textit`,
}

func closestMacro(target string) string {
	if target == "" {
		return ""
	}
	if aliased, ok := macroAliases[target]; ok {
		return aliased
	}
	best := ""
	bestDist := 3 // only suggest Levenshtein <= 2
	for _, cand := range commonMacros {
		if cand == target {
			continue
		}
		d := levenshtein(target, cand)
		if d < bestDist {
			bestDist = d
			best = cand
		}
	}
	return best
}

func levenshtein(a, b string) int {
	ra := []rune(a)
	rb := []rune(b)
	if len(ra) == 0 {
		return len(rb)
	}
	if len(rb) == 0 {
		return len(ra)
	}
	prev := make([]int, len(rb)+1)
	curr := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		curr[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			del := prev[j] + 1
			ins := curr[j-1] + 1
			sub := prev[j-1] + cost
			m := del
			if ins < m {
				m = ins
			}
			if sub < m {
				m = sub
			}
			curr[j] = m
		}
		prev, curr = curr, prev
	}
	return prev[len(rb)]
}

func extractTrailingToken(msg, prefix string) string {
	idx := strings.Index(msg, prefix)
	if idx < 0 {
		return ""
	}
	rest := strings.TrimSpace(msg[idx+len(prefix):])
	return strings.TrimRight(rest, ".")
}

func extractBetween(s, start, end string) string {
	i := strings.Index(s, start)
	if i < 0 {
		return ""
	}
	rest := s[i+len(start):]
	j := strings.Index(rest, end)
	if j < 0 {
		return ""
	}
	return strings.TrimSpace(rest[:j])
}

func parseMismatchedEnv(msg string) (beginEnv string, openLine int, endEnv string) {
	beginEnv = extractBetween(msg, `\begin{`, `}`)
	if lineStr := extractBetween(msg, "on input line ", " ended by"); lineStr != "" {
		for _, ch := range lineStr {
			if ch >= '0' && ch <= '9' {
				openLine = openLine*10 + int(ch-'0')
			}
		}
	}
	endEnv = extractBetween(msg, `\end{`, `}`)
	return beginEnv, openLine, endEnv
}
