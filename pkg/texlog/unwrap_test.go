package texlog_test

import (
	"bytes"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Rhythm2310/recto-tex/pkg/texlog"
)

func TestUnwrapLinesReassembles79ByteWrapsAndSplitUTF8(t *testing.T) {
	// Construct a line with a 3-byte UTF-8 character ('—', E2 80 94) split across the 79-byte boundary:
	// 78 ASCII bytes + 1st byte of '—' on line 1 (79 bytes total), remaining 2 bytes + "end" on line 2.
	prefix := strings.Repeat("a", 78)
	emDash := "—" // 3 bytes in UTF-8: 0xe2, 0x80, 0x94
	var raw bytes.Buffer
	raw.WriteString(prefix)
	raw.WriteByte(emDash[0])
	raw.WriteByte('\n')
	raw.WriteString(emDash[1:])
	raw.WriteString("rest of message\n")

	lines, truncated, err := texlog.UnwrapLines(&raw)
	if err != nil {
		t.Fatalf("UnwrapLines() error: %v", err)
	}
	if truncated {
		t.Fatal("did not expect truncated=true")
	}
	if len(lines) != 1 {
		t.Fatalf("expected 1 reassembled line, got %d: %q", len(lines), lines)
	}
	want := prefix + emDash + "rest of message"
	if lines[0] != want {
		t.Fatalf("got %q, want %q", lines[0], want)
	}
	if !utf8.ValidString(lines[0]) {
		t.Fatalf("reassembled string is not valid UTF-8: %q", lines[0])
	}
}

func TestUnwrapLinesRespectsBoundariesAndOpenPaths(t *testing.T) {
	// 79-byte line followed by "! " must NOT join unless preceding line is inside an open path.
	line79 := strings.Repeat("x", 79)
	input := line79 + "\n! Undefined control sequence.\nl.12 \\foo\n"
	lines, _, err := texlog.UnwrapLines(strings.NewReader(input))
	if err != nil {
		t.Fatalf("UnwrapLines() error: %v", err)
	}
	if len(lines) != 3 || lines[0] != line79 || lines[1] != "! Undefined control sequence." {
		t.Fatalf("unexpected non-join split: %q", lines)
	}

	// Open file path wrapped across 79 bytes SHOULD join.
	pathPart1 := "(" + strings.Repeat("dir/", 19) + "ch" // 1 + 76 + 2 = 79 bytes
	pathPart2 := "apter1.tex\n"
	lines2, _, err := texlog.UnwrapLines(strings.NewReader(pathPart1 + "\n" + pathPart2))
	if err != nil {
		t.Fatalf("UnwrapLines() open path error: %v", err)
	}
	if len(lines2) != 1 || lines2[0] != pathPart1+"apter1.tex" {
		t.Fatalf("expected wrapped open file path to join, got %q", lines2)
	}

	// Self-contained shipout line of 79 bytes must NOT join next line.
	shipout := "[1" + strings.Repeat(" ", 76) + "]"
	if len(shipout) != 79 {
		t.Fatalf("test setup error: len=%d", len(shipout))
	}
	lines3, _, err := texlog.UnwrapLines(strings.NewReader(shipout + "\nnext line\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(lines3) != 2 {
		t.Fatalf("expected shipout line not to join, got %q", lines3)
	}
}
