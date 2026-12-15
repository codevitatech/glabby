package diff

import (
	"math"
	"strings"
	"testing"
	"unicode/utf8"

	"gitlab.com/codevita-solutions/glabby/internal/textsafe"
)

func FuzzParse(f *testing.F) {
	seeds := []string{
		"",
		"\n",
		"\r\n",
		"@@ -1,2 +1,2 @@\n-old\n+new\n",
		"@@ -0,0 +1,2 @@\n+a\n+b\n",
		"@@ -1,2 +0,0 @@\n-a\n-b\n",
		"@@ -1,1 +1,1 @@\r\n ctx\r\n-a\r\n+b\r\n\\ No newline at end of file\r\n",
		"diff --git a/f b/f\n--- a/f\n+++ b/f\n@@ -1,1 +1,1 @@\n+x\n",
		"@@ -9999999999,1 +x @@\n+line\n",
		"@@ -2147483647,1 +2147483647,1 @@\n a\n b\n",
		"@@ -1,1 +1,1 @@\n+\x1b]52;c;YWJj\x07\x1b[2J\u202e\u200b\x00\u009b2J\u00a0\u3000\tfoo\n",
		"@@\n\t\x1b[31mred\x1b[0m\n",
		"@@ -1 +1 @@\n\n\xff\xfe\n",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, text string) {
		lines, hunks := Parse(text)

		if maxLines := strings.Count(text, "\n") + 1; len(lines) > maxLines {
			t.Fatalf("len(lines) = %d > %d", len(lines), maxLines)
		}
		for i, h := range hunks {
			if h.Start < 0 || h.Start >= len(lines) {
				t.Fatalf("hunk[%d].Start = %d out of range [0,%d)", i, h.Start, len(lines))
			}
			if lines[h.Start].Kind != Header || lines[h.Start].Text != h.Header {
				t.Fatalf("hunk[%d] does not match lines[%d] = %+v", i, h.Start, lines[h.Start])
			}
		}
		for i, l := range lines {
			checkLineInvariants(t, i, l)
		}
	})
}

func checkLineInvariants(t *testing.T, idx int, l Line) {
	t.Helper()
	checkLineText(t, idx, l.Text)
	checkLineNumbers(t, idx, l)
}

func checkLineText(t *testing.T, idx int, text string) {
	t.Helper()
	if !utf8.ValidString(text) {
		t.Fatalf("line[%d].Text is invalid UTF-8: %q", idx, text)
	}
	for j := range len(text) {
		if b := text[j]; b < 0x20 || b == 0x7f {
			t.Fatalf("line[%d].Text has control byte 0x%02x in %q", idx, b, text)
		}
	}
	for _, r := range text {
		if (r >= 0x80 && r <= 0x9f) || textsafe.Hidden(r) {
			t.Fatalf("line[%d].Text has unsafe rune %U in %q", idx, r, text)
		}
	}
}

func checkLineNumbers(t *testing.T, idx int, l Line) {
	t.Helper()
	if l.Old < 0 || l.Old > math.MaxInt32 || l.New < 0 || l.New > math.MaxInt32 {
		t.Fatalf("line[%d] numbers out of range: Old=%d New=%d", idx, l.Old, l.New)
	}
	if (l.Kind == Add && l.Old != 0) || (l.Kind == Del && l.New != 0) {
		t.Fatalf("line[%d] has unexpected side number: %+v", idx, l)
	}
	if (l.Kind == Header || l.Kind == Note) && (l.Old != 0 || l.New != 0) {
		t.Fatalf("line[%d] header/note has line numbers: %+v", idx, l)
	}
}
