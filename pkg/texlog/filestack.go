package texlog

import (
	"path"
	"strings"
)

var knownTeXExtensions = []string{
	".tex", ".sty", ".cls", ".aux", ".def", ".fd", ".clo", ".cfg",
	".bbl", ".bcf", ".toc", ".out", ".lua", ".ldf", ".bbx", ".cbx",
	".lbx", ".bst", ".lof", ".lot", ".nav", ".snm", ".vrb", ".idx",
}

// FileStack tracks TeX's active \input / \usepackage hierarchy across
// unwrapped transcript lines while ignoring non-file parentheses.
type FileStack struct {
	stack             []string
	nonFileParenDepth int
}

// NewFileStack initializes an empty FileStack.
func NewFileStack() *FileStack {
	return &FileStack{}
}

// CurrentFile returns the active source file path on top of the stack, or "".
func (fs *FileStack) CurrentFile() string {
	if len(fs.stack) == 0 {
		return ""
	}
	return fs.stack[len(fs.stack)-1]
}

// FeedLine scans line character-by-character to update the active file stack.
func (fs *FileStack) FeedLine(line string) {
	// Never treat TeX source-context lines ("l.42 ...") or error headers as file opens.
	if isLineContextPrefix([]byte(line)) || strings.HasPrefix(line, "! ") {
		return
	}

	inQuotes := false
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if ch == '"' {
			inQuotes = !inQuotes
			continue
		}
		if inQuotes {
			continue
		}

		switch ch {
		case '(':
			tok, advance, quoted := scanParenToken(line[i+1:])
			if tok != "" && isValidTeXFileToken(tok, quoted) {
				fs.stack = append(fs.stack, normalizeLogPath(tok))
				i += advance
			} else {
				fs.nonFileParenDepth++
			}
		case ')':
			if fs.nonFileParenDepth > 0 {
				fs.nonFileParenDepth--
			} else if len(fs.stack) > 1 {
				fs.stack = fs.stack[:len(fs.stack)-1]
			}
		}
	}
}

func scanParenToken(rest string) (token string, advance int, quoted bool) {
	if len(rest) == 0 {
		return "", 0, false
	}
	if rest[0] == '"' {
		end := strings.IndexByte(rest[1:], '"')
		if end > 0 {
			return rest[1 : 1+end], end + 2, true
		}
		return "", 0, false
	}

	i := 0
	for i < len(rest) {
		c := rest[i]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == ')' || c == '(' {
			break
		}
		i++
	}
	return rest[:i], i, false
}

func isValidTeXFileToken(tok string, quoted bool) bool {
	if tok == "" {
		return false
	}
	lower := strings.ToLower(tok)
	for _, ext := range knownTeXExtensions {
		if strings.HasSuffix(lower, ext) {
			return true
		}
	}
	if strings.HasPrefix(tok, "./") || strings.HasPrefix(tok, "../") || strings.HasPrefix(tok, "/") {
		return !strings.Contains(tok, "://")
	}
	if len(tok) >= 3 && ((tok[0] >= 'A' && tok[0] <= 'Z') || (tok[0] >= 'a' && tok[0] <= 'z')) && tok[1] == ':' && (tok[2] == '\\' || tok[2] == '/') {
		return true
	}
	if quoted && (strings.Contains(tok, "/") || strings.Contains(tok, `\`)) {
		return true
	}
	return false
}

func normalizeLogPath(p string) string {
	slash := strings.ReplaceAll(p, "\\", "/")
	if strings.HasPrefix(slash, "./") {
		return "./" + path.Clean(strings.TrimPrefix(slash, "./"))
	}
	return path.Clean(slash)
}
