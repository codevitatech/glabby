package diff

import (
	"math"
	"strings"
	"testing"

	"gitlab.com/codevita-solutions/glabby/internal/textsafe"
)

func TestParseEmpty(t *testing.T) {
	for _, in := range []string{"", "\n", "\r\n"} {
		lines, hunks := Parse(in)
		if len(lines) != 0 || len(hunks) != 0 {
			t.Errorf("Parse(%q) = (%d lines, %d hunks), want empty", in, len(lines), len(hunks))
		}
	}
}

func TestParseTwoHunks(t *testing.T) {
	in := strings.Join([]string{
		"@@ -1,3 +1,4 @@ package main",
		" line1",
		"-old2",
		"+new2",
		"+new3",
		" line3",
		"@@ -10,2 +11,2 @@ func run()",
		"-before",
		"+after",
		" end",
		"",
	}, "\n")

	lines, hunks := Parse(in)

	wantLines := []Line{
		{Kind: Header, Old: 0, New: 0, Text: "@@ -1,3 +1,4 @@ package main"},
		{Kind: Context, Old: 1, New: 1, Text: "line1"},
		{Kind: Del, Old: 2, New: 0, Text: "old2"},
		{Kind: Add, Old: 0, New: 2, Text: "new2"},
		{Kind: Add, Old: 0, New: 3, Text: "new3"},
		{Kind: Context, Old: 3, New: 4, Text: "line3"},
		{Kind: Header, Old: 0, New: 0, Text: "@@ -10,2 +11,2 @@ func run()"},
		{Kind: Del, Old: 10, New: 0, Text: "before"},
		{Kind: Add, Old: 0, New: 11, Text: "after"},
		{Kind: Context, Old: 11, New: 12, Text: "end"},
	}
	wantHunks := []Hunk{
		{Header: "@@ -1,3 +1,4 @@ package main", Start: 0},
		{Header: "@@ -10,2 +11,2 @@ func run()", Start: 6},
	}

	assertLinesEqual(t, lines, wantLines)
	assertHunksEqual(t, hunks, wantHunks)
}

func TestParseAdditionsOnly(t *testing.T) {
	in := "@@ -0,0 +1,3 @@\n+first\n+second\n+third\n"
	lines, hunks := Parse(in)

	wantLines := []Line{
		{Kind: Header, Old: 0, New: 0, Text: "@@ -0,0 +1,3 @@"},
		{Kind: Add, Old: 0, New: 1, Text: "first"},
		{Kind: Add, Old: 0, New: 2, Text: "second"},
		{Kind: Add, Old: 0, New: 3, Text: "third"},
	}
	wantHunks := []Hunk{{Header: "@@ -0,0 +1,3 @@", Start: 0}}

	assertLinesEqual(t, lines, wantLines)
	assertHunksEqual(t, hunks, wantHunks)
}

func TestParseDeletionsOnly(t *testing.T) {
	in := "@@ -1,3 +0,0 @@\n-one\n-two\n-three\n"
	lines, hunks := Parse(in)

	wantLines := []Line{
		{Kind: Header, Old: 0, New: 0, Text: "@@ -1,3 +0,0 @@"},
		{Kind: Del, Old: 1, New: 0, Text: "one"},
		{Kind: Del, Old: 2, New: 0, Text: "two"},
		{Kind: Del, Old: 3, New: 0, Text: "three"},
	}
	wantHunks := []Hunk{{Header: "@@ -1,3 +0,0 @@", Start: 0}}

	assertLinesEqual(t, lines, wantLines)
	assertHunksEqual(t, hunks, wantHunks)
}

func TestParseNoNewlineNote(t *testing.T) {
	in := strings.Join([]string{
		"@@ -1,2 +1,2 @@",
		"-old",
		`\ No newline at end of file`,
		"+new",
		`\ No newline at end of file`,
		" after",
		"",
	}, "\n")

	lines, _ := Parse(in)
	wantLines := []Line{
		{Kind: Header, Old: 0, New: 0, Text: "@@ -1,2 +1,2 @@"},
		{Kind: Del, Old: 1, New: 0, Text: "old"},
		{Kind: Note, Old: 0, New: 0, Text: `\ No newline at end of file`},
		{Kind: Add, Old: 0, New: 1, Text: "new"},
		{Kind: Note, Old: 0, New: 0, Text: `\ No newline at end of file`},
		{Kind: Context, Old: 2, New: 2, Text: "after"},
	}
	assertLinesEqual(t, lines, wantLines)
}

func TestParseCRLF(t *testing.T) {
	in := "@@ -1,2 +1,2 @@\r\n ctx\r\n-old\r\n+new\r\n"
	lines, hunks := Parse(in)

	wantLines := []Line{
		{Kind: Header, Old: 0, New: 0, Text: "@@ -1,2 +1,2 @@"},
		{Kind: Context, Old: 1, New: 1, Text: "ctx"},
		{Kind: Del, Old: 2, New: 0, Text: "old"},
		{Kind: Add, Old: 0, New: 2, Text: "new"},
	}
	wantHunks := []Hunk{{Header: "@@ -1,2 +1,2 @@", Start: 0}}

	assertLinesEqual(t, lines, wantLines)
	assertHunksEqual(t, hunks, wantHunks)
}

func TestParsePreambleBeforeFirstHunk(t *testing.T) {
	in := strings.Join([]string{
		"diff --git a/acme/payments.go b/acme/payments.go",
		"--- a/acme/payments.go",
		"+++ b/acme/payments.go",
		"@@ -5,1 +5,1 @@",
		"-old",
		"+new",
		"",
	}, "\n")

	lines, hunks := Parse(in)
	wantLines := []Line{
		{Kind: Context, Old: 0, New: 0, Text: "diff --git a/acme/payments.go b/acme/payments.go"},
		{Kind: Context, Old: 0, New: 0, Text: "--- a/acme/payments.go"},
		{Kind: Context, Old: 0, New: 0, Text: "+++ b/acme/payments.go"},
		{Kind: Header, Old: 0, New: 0, Text: "@@ -5,1 +5,1 @@"},
		{Kind: Del, Old: 5, New: 0, Text: "old"},
		{Kind: Add, Old: 0, New: 5, Text: "new"},
	}
	wantHunks := []Hunk{{Header: "@@ -5,1 +5,1 @@", Start: 3}}

	assertLinesEqual(t, lines, wantLines)
	assertHunksEqual(t, hunks, wantHunks)
}

func TestParseHostileLine(t *testing.T) {
	hostile := "a\x1b]52;c;YWJj\x07b\x1b[2Jc\u202ed\u200be\x00f\u009b2Jg\u00a0h\u3000i"
	in := "@@ -1,1 +1,1 @@ " + hostile + "\n+" + hostile + "\n"

	lines, hunks := Parse(in)
	if len(lines) != 2 || len(hunks) != 1 {
		t.Fatalf("got %d lines, %d hunks; want 2, 1", len(lines), len(hunks))
	}

	wantText := "abcdefghi"
	if lines[1].Text != wantText {
		t.Errorf("lines[1].Text = %q, want %q", lines[1].Text, wantText)
	}
	wantHeader := "@@ -1,1 +1,1 @@ " + wantText
	if lines[0].Text != wantHeader || hunks[0].Header != wantHeader {
		t.Errorf("header = (%q, %q), want %q", lines[0].Text, hunks[0].Header, wantHeader)
	}
	for i, l := range lines {
		for _, r := range l.Text {
			if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) || textsafe.Hidden(r) {
				t.Errorf("line %d still contains unsafe rune %U in %q", i, r, l.Text)
			}
		}
	}
}

func TestParseTabsExpanded(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{"leading tab", "+\tfoo", "    foo"},
		{"two leading tabs", "+\t\tfoo", "        foo"},
		{"mid-line tab at col 1", "+a\tb", "a   b"},
		{"mid-line tab at col 4", "+abcd\te", "abcd    e"},
		{"tab after stripped escape", "+\x1b[31m\tred\x1b[0m", "    red"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			lines, _ := Parse("@@ -1,1 +1,1 @@\n" + tc.raw + "\n")
			if len(lines) != 2 {
				t.Fatalf("got %d lines, want 2", len(lines))
			}
			if lines[1].Text != tc.want {
				t.Errorf("Text = %q, want %q", lines[1].Text, tc.want)
			}
		})
	}
}

func TestParseBadHeader(t *testing.T) {
	headers := []string{
		"@@ -9999999999,1 +x @@",
		"@@ -x,1 +5,1 @@",
		"@@ -1,9999999999 +1,1 @@",
		"@@",
		"@@ -1,1 @@",
	}
	for _, hdr := range headers {
		t.Run(hdr, func(t *testing.T) {
			in := hdr + "\n ctx\n-del\n+add\n"
			lines, hunks := Parse(in)
			if len(hunks) != 1 || hunks[0].Start != 0 {
				t.Fatalf("hunks = %+v, want 1 hunk at 0", hunks)
			}
			wantLines := []Line{
				{Kind: Header, Old: 0, New: 0, Text: hdr},
				{Kind: Context, Old: 1, New: 1, Text: "ctx"},
				{Kind: Del, Old: 2, New: 0, Text: "del"},
				{Kind: Add, Old: 0, New: 2, Text: "add"},
			}
			assertLinesEqual(t, lines, wantLines)
		})
	}
}

func TestParseMaxInt32Cap(t *testing.T) {
	in := "@@ -2147483647,3 +2147483647,3 @@\n a\n b\n-c\n+d\n"
	lines, _ := Parse(in)
	wantLines := []Line{
		{Kind: Header, Old: 0, New: 0, Text: "@@ -2147483647,3 +2147483647,3 @@"},
		{Kind: Context, Old: math.MaxInt32, New: math.MaxInt32, Text: "a"},
		{Kind: Context, Old: math.MaxInt32, New: math.MaxInt32, Text: "b"},
		{Kind: Del, Old: math.MaxInt32, New: 0, Text: "c"},
		{Kind: Add, Old: 0, New: math.MaxInt32, Text: "d"},
	}
	assertLinesEqual(t, lines, wantLines)
}

func TestParseLongLineNotTruncated(t *testing.T) {
	long := strings.Repeat("x", 5000)
	lines, _ := Parse("@@ -1,1 +1,1 @@\n+" + long + "\n")
	if len(lines) != 2 {
		t.Fatalf("got %d lines, want 2", len(lines))
	}
	if lines[1].Text != long {
		t.Fatalf("long line truncated: got len=%d, want %d", len(lines[1].Text), len(long))
	}
}

func assertLinesEqual(t *testing.T, got, want []Line) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("len(lines) = %d, want %d\ngot:  %+v\nwant: %+v", len(got), len(want), got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func assertHunksEqual(t *testing.T, got, want []Hunk) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("len(hunks) = %d, want %d\ngot:  %+v\nwant: %+v", len(got), len(want), got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("hunk[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}
