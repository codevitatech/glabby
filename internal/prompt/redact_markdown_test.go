package prompt

import (
	"strings"
	"testing"
)

const (
	mdPassword = "Zq7vbn2" + "Lx4Tr9"
	mdWords    = "swordfishmelon" + "giraffe"
)

// markdownForms are the places a line stands in: a list, a quote, a diff and a
// job log.
var markdownForms = []string{
	"", "- ", "* ", "1. ", "> ", "> - ", "+", "-", "+- ", " ",
	"2026-12-22T10:00:00.000000Z 01O ", "2026-12-22T10:00:00.000000Z 00O+ ",
}

// inForms redacts line in every form, with newlines and as a one-line field,
// and hands each result to check.
func inForms(line string, check func(in, out string)) {
	for _, form := range markdownForms {
		in := form + strings.ReplaceAll(line, "\n", "\n"+form)
		out, _ := Redact(in)
		check(in, out)
		out, _ = cleanAndRedactInline(in)
		check(in, out)
	}
}

func TestRedactMarkdownNames(t *testing.T) {
	lines := []string{
		"**Password:** %s",
		"**Password**: %s",
		"__password__: %s",
		"*password*: %s",
		"_password_: %s",
		"***Password:*** %s",
		"**_Password:_** %s",
		"**Password** : %s",
		"**Password**= %s",
		"**Password:**%s",
		"*password:*%s",
		"**password: %s**",
		"*password: %s*",
		"**API key:** %s",
		"**pwd:** %s",
		"**DB password:** %s",
		"The **password:** %s",
		"**Note: password:** %s",
		"**Password:** `%s`",
		"**Password:** \"%s\"",
		"**Password:** \"ab\\\"%s\"",
		"**password: %s",
		"**Authorization:** Bearer %s",
		"| password | %s |",
		"| Password: | `%s` |",
		"| **API key** | **%s** |",
		"| `DB_PASSWORD` | %s |",
		"| db.password | %s",
		"| prod | token | %s | x |",
		"| name | value |\n|---|---|\n| password | %s |",
		"| key | %s |",
		"| password | a\\|%s |",
	}
	for _, format := range lines {
		t.Run(format, func(t *testing.T) {
			inForms(strings.Replace(format, "%s", mdPassword, 1), func(in, out string) {
				if secretSurvives(out, mdPassword) {
					t.Errorf("Redact(%q) = %q", in, out)
				}
			})
		})
	}
}

// A dotted name is a property only as the first word of its line, as in the
// plain form.
func TestRedactMarkdownDottedName(t *testing.T) {
	for _, form := range []string{"", "- ", "+", "-", "+- ", " "} {
		in := form + "**db.password:** " + mdPassword
		if out, _ := Redact(in); secretSurvives(out, mdPassword) {
			t.Errorf("Redact(%q) = %q", in, out)
		}
	}
}

// The header row of a table stays whatever it holds. A one-line field has no
// rows, so this holds for text with its newlines.
func TestMarkdownHeaderRowStays(t *testing.T) {
	for _, form := range markdownForms {
		in := form + "| Token | v2 |\n" + form + "|:--|--:|"
		if out, _ := Redact(in); out != in {
			t.Errorf("Redact(%q) = %q", in, out)
		}
	}
}

// What the plain form hides, the emphasised one hides too.
func TestRedactMarkdownHidesWhatThePlainFormHides(t *testing.T) {
	for _, plain := range []string{
		"password: " + mdWords, "Key: " + mdPassword, "API key: " + mdWords,
		"token = " + mdWords, "client secret: " + mdWords,
	} {
		name, value, _ := strings.Cut(plain, mdSeparator(plain))
		sep := mdSeparator(plain)
		for _, line := range []string{
			"**" + name + sep + "** " + value, "__" + name + "__" + sep + " " + value,
			"**" + plain + "**",
		} {
			inForms(line, func(in, out string) {
				if secretSurvives(out, value) {
					t.Errorf("Redact(%q) = %q", in, out)
				}
			})
		}
	}
}

func mdSeparator(plain string) string {
	if strings.Contains(plain, "=") {
		return "="
	}
	return ":"
}

func TestMarkdownStaysReadable(t *testing.T) {
	for _, line := range []string{
		"**Key:** main",
		"**Key**: main",
		"Set the **Token** in the settings.",
		"**Tokens used:** 5",
		"**Note:** restart the runner",
		"| password | description |\n|---|---|",
		"| password | string |\n| - | - |",
		"| token | string | yes |",
		"| password | The user password. |",
		"| password | - |",
		"| password | ✅ |",
		"| password | $DB_PASSWORD |",
		"| password | **required** |",
		"| key | main |",
		"| key | v1 |",
		"| Tokens used | 5 |",
		"| the password of x1 | y2 |",
		"a || b",
		"token := a || b2",
		"cat password | grep x1",
		"| grep password | head -n1",
		"if x | password | y {",
		"│ password │ x1y2z3 │",
		"func f(a *Token, b *Key) {}",
		"*p = q2",
		"ls *.go **/*.ts",
		"ls **/*.token",
		"x := a**b",
		"/* token */ int a = 0;",
		"def __init__(self): pass",
		"jq -r '.token'",
		"| jq '.token'",
	} {
		t.Run(line, func(t *testing.T) {
			inForms(line, func(in, out string) {
				// The one-line field joins the delimiter row to the header.
				if out != in && out != strings.ReplaceAll(in, "\n", " ") {
					t.Errorf("Redact(%q) = %q", in, out)
				}
			})
		})
	}
}

// A single "*" or "_" around a line goes, though its end is merged with another
// run or the value holds a run of its own.
func TestRedactMarkdownMergedEnds(t *testing.T) {
	for _, line := range []string{
		"*password: %s_*", "*password: **%s***", "*password: *%s* ", "_\"password\": _%s_", "*token:**%s",
	} {
		t.Run(line, func(t *testing.T) {
			inForms(strings.Replace(line, "%s", mdPassword, 1), func(in, out string) {
				if secretSurvives(out, mdPassword) {
					t.Errorf("Redact(%q) = %q", in, out)
				}
			})
		})
	}
}

// Emphasis after a written newline or tab, or what is left of a colour.
func TestRedactMarkdownAfterEscapes(t *testing.T) {
	for _, line := range []string{
		`{"description":"## Setup\n**API_KEY:** %s"}`, `a\r**password:** %s`, `a\t__token__: %s`,
		"[1m**Password:** %s", "[0;32m**Password:** %s",
	} {
		t.Run(line, func(t *testing.T) {
			inForms(strings.Replace(line, "%s", mdPassword, 1), func(in, out string) {
				if secretSurvives(out, mdPassword) {
					t.Errorf("Redact(%q) = %q", in, out)
				}
			})
		})
	}
}

// Only the first row of a table can be its header, and a header row keeps a
// cell of plain words or a short one.
func TestRedactMarkdownHeaderLikeRows(t *testing.T) {
	for _, table := range []string{
		"| user | a |\n| password | %s |\n| - | - |",
		"| Password | %s |\n|---|---|\n| User | bob |",
	} {
		for _, form := range markdownForms {
			in := form + strings.ReplaceAll(strings.Replace(table, "%s", mdPassword, 1), "\n", "\n"+form)
			if out, _ := Redact(in); secretSurvives(out, mdPassword) {
				t.Errorf("Redact(%q) = %q", in, out)
			}
		}
	}
}

// A short cell below the first row is data, whatever stands under it.
func TestRedactMarkdownShortCellBelowTheFirstRow(t *testing.T) {
	in := "| user | a |\n| password | q7Z |\n| - | - |"
	if out, _ := Redact(in); strings.Contains(out, "q7Z") {
		t.Errorf("Redact(%q) = %q", in, out)
	}
}

// A marker that the text holds keeps its "]".
func TestRedactMarkdownKeepsAWholeMarker(t *testing.T) {
	for _, in := range []string{`**password:** \[MASKED]`, `**password:** x\[MASKED]`} {
		if out, _ := Redact(in); out != "**password:** [MASKED]" {
			t.Errorf("Redact(%q) = %q", in, out)
		}
	}
}

// The run without emphasis happens once, though the private key pass joins
// lines in it and so shows emphasis that could be removed again.
func TestRedactMarkdownRunsOnceWithoutEmphasis(t *testing.T) {
	const key = "-----BEGIN* PRIVATE" + " KEY-----\n-----END PRIVATE" + " KEY----- "
	for k := 1; k < 40; k += 13 {
		in := ": " + strings.Repeat("*a ", k) + strings.Repeat(key, k)
		if _, _, tr := redactTracked(in, sentinel, true, nil); tr.reruns != 1 {
			t.Errorf("k=%d: %d runs without emphasis, want 1", k, tr.reruns)
		}
	}
}

// The rules of redact_older.go look with the short names, too, at the text
// without its emphasis.
func TestRedactMarkdownShortDottedName(t *testing.T) {
	for _, in := range []string{"see app.pwd: " + mdPassword, "see **app.pwd:** " + mdPassword, "see **app.pwd**: " + mdPassword} {
		if out, _ := Redact(in); secretSurvives(out, mdPassword) {
			t.Errorf("Redact(%q) = %q", in, out)
		}
	}
}
