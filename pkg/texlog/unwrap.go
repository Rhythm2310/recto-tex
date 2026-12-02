package texlog

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"strings"
)

const (
	// ClassicTeXWrapWidth is TeX's default 79-byte transcript wrap column.
	ClassicTeXWrapWidth = 79
	// MaxScannerLineBytes caps individual log line size at 1 MiB.
	MaxScannerLineBytes = 1 << 20
	// MaxLogBytes caps total transcript bytes read to guard against runaway loops.
	MaxLogBytes int64 = 32 << 20
)

// UnwrapLines reassembles 79-byte hard-wrapped TeX log lines while preserving
// split multi-byte UTF-8 sequences and respecting diagnostic boundaries.
func UnwrapLines(r io.Reader) ([]string, bool, error) {
	limited := io.LimitReader(r, MaxLogBytes+1)
	scanner := bufio.NewScanner(limited)
	scanner.Buffer(make([]byte, 64*1024), MaxScannerLineBytes)

	var (
		lines      []string
		pending    []byte
		lastRawLen int
		totalRead  int64
		truncated  bool
	)

	flush := func() {
		if pending != nil {
			lines = append(lines, string(pending))
			pending = nil
			lastRawLen = 0
		}
	}

	for scanner.Scan() {
		raw := bytes.TrimSuffix(scanner.Bytes(), []byte{'\r'})
		totalRead += int64(len(raw)) + 1
		if totalRead > MaxLogBytes {
			truncated = true
			break
		}

		if pending != nil && shouldJoinWrappedLine(pending, lastRawLen, raw) {
			pending = append(pending, raw...)
			lastRawLen = len(raw)
			continue
		}

		flush()
		pending = append([]byte(nil), raw...)
		lastRawLen = len(raw)
	}
	flush()

	if err := scanner.Err(); err != nil {
		return lines, truncated, fmt.Errorf("texlog: scan transcript: %w", err)
	}
	return lines, truncated, nil
}

func shouldJoinWrappedLine(prev []byte, prevRawLen int, next []byte) bool {
	if prevRawLen != ClassicTeXWrapWidth || len(next) == 0 {
		return false
	}
	if isSelfContainedRecord(prev) {
		return false
	}
	if startsNewRecord(next) && !endsInsideOpenPath(prev) {
		return false
	}
	return true
}

func isSelfContainedRecord(line []byte) bool {
	trimmed := bytes.TrimSpace(line)
	if len(trimmed) == 0 {
		return true
	}
	if bytes.HasPrefix(trimmed, []byte("Transcript written on ")) ||
		bytes.HasPrefix(trimmed, []byte("Output written on ")) {
		return true
	}
	// Balanced shipout page progress marker like [1] or [12{...}]
	if trimmed[0] == '[' && trimmed[len(trimmed)-1] == ']' {
		return true
	}
	return false
}

func startsNewRecord(line []byte) bool {
	if bytes.HasPrefix(line, []byte("! ")) {
		return true
	}
	if isLineContextPrefix(line) {
		return true
	}
	if hasFileLineErrorPrefix(string(line)) {
		return true
	}
	return false
}

func isLineContextPrefix(line []byte) bool {
	if len(line) < 3 || line[0] != 'l' || line[1] != '.' {
		return false
	}
	i := 2
	for i < len(line) && line[i] >= '0' && line[i] <= '9' {
		i++
	}
	return i > 2 && i < len(line) && line[i] == ' '
}

func hasFileLineErrorPrefix(line string) bool {
	_, _, _, ok := parseFileLinePrefix(line)
	return ok
}

// parseFileLinePrefix parses "<path>:<line>: <message>" without brittle regexes.
func parseFileLinePrefix(line string) (file string, lineNum int, msg string, ok bool) {
	// Skip leading drive letter prefix on Windows paths (e.g. C:\...)
	searchFrom := 0
	if len(line) >= 2 && ((line[0] >= 'A' && line[0] <= 'Z') || (line[0] >= 'a' && line[0] <= 'z')) && line[1] == ':' {
		searchFrom = 2
	}
	for i := searchFrom; i < len(line); i++ {
		if line[i] != ':' {
			continue
		}
		rest := line[i+1:]
		j := 0
		for j < len(rest) && rest[j] >= '0' && rest[j] <= '9' {
			j++
		}
		if j == 0 || j+2 > len(rest) || rest[j] != ':' || rest[j+1] != ' ' {
			continue
		}
		candidateFile := strings.TrimSpace(line[:i])
		if candidateFile == "" || strings.ContainsAny(candidateFile, "\t") {
			continue
		}
		n := 0
		for k := 0; k < j; k++ {
			n = n*10 + int(rest[k]-'0')
		}
		if n <= 0 {
			continue
		}
		return candidateFile, n, rest[j+2:], true
	}
	return "", 0, "", false
}

func endsInsideOpenPath(line []byte) bool {
	s := string(line)
	lastOpen := strings.LastIndexByte(s, '(')
	lastClose := strings.LastIndexByte(s, ')')
	if lastOpen > lastClose {
		after := s[lastOpen+1:]
		if strings.HasPrefix(after, "./") || strings.HasPrefix(after, "../") ||
			strings.HasPrefix(after, "/") || strings.HasPrefix(after, `"`) ||
			(len(after) >= 2 && after[1] == ':') ||
			strings.Contains(after, "/") || strings.Contains(after, `\`) {
			return true
		}
	}
	return false
}
