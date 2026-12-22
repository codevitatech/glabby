package prompt

import (
	"strings"
	"testing"
	"time"
)

// The fake secrets are built from parts so no scanner takes them for real (#244).
const (
	nestPW  = "hunt" + "er2xyz"
	nestKey = "x9Qv7Lm2" + "Pq8Rt4Wz"
)

// redactCase is one row: in with %S% and %K% for the fake secrets, and the
// exact output ("" for unchanged).
type redactCase struct{ name, in, want string }

func runRedactCases(t *testing.T, cases []redactCase) {
	t.Helper()
	r := strings.NewReplacer("%S%", nestPW, "%K%", nestKey)
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			in := r.Replace(tt.in)
			want := r.Replace(tt.want)
			if want == "" {
				want = in
			}
			out, n := Redact(in)
			if out != want {
				t.Errorf("Redact(%q)\n got %q\nwant %q", in, out, want)
			}
			if markers := strings.Count(want, maskToken) - strings.Count(in, maskToken); n != markers {
				t.Errorf("Redact(%q) count = %d, want %d", in, n, markers)
			}
		})
	}
}

func TestRedactEscapedJSON(t *testing.T) {
	const m = maskToken
	runRedactCases(t, []redactCase{
		{"marker alone", `{\"password\": [MASKED]}`, ""},
		{"marker before an escaped quote", `{\"password\": [MASKED]\", \"a\": 1}`, ""},
		{"depth 1", `{\"password\": \"%S%\"}`, `{\"password\": \"` + m + `\"}`},
		{"depth 3", `{\\\"password\\\": \\\"%S%\\\"}`, `{\\\"password\\\": \\\"` + m + `\\\"}`},
		{"depth 7", `{\\\\\\\"password\\\\\\\": \\\\\\\"%S%\\\\\\\"}`, `{\\\\\\\"password\\\\\\\": \\\\\\\"` + m + `\\\\\\\"}`},
		{"depth 2", `{\\"password\\": \\"%S%\\"}`, `{\\"password\\": \\"` + m + `\\"}`},
		{"depth 4", `{\\\\"password\\\\": \\\\"%S%\\\\"}`, `{\\\\"password\\\\": \\\\"` + m + `\\\\"}`},
		{"depth 5", `{\\\\\"password\\\\\": \\\\\"%S%\\\\\"}`, `{\\\\\"password\\\\\": \\\\\"` + m + `\\\\\"}`},
		{"dotted key", `{\"db.password\": \"%S%\"}`, `{\"db.password\": \"` + m + `\"}`},
		{"dashes and prefix", `{\"x-api-key\":\"%S%\"}`, `{\"x-api-key\":\"` + m + `\"}`},
		{"spaces and tabs around the colon", "{\\\"token\\\" \t:\t \\\"%S%\\\"}", "{\\\"token\\\" \t:\t \\\"" + m + "\\\"}"},
		{"written newline before the value", `{\"token\":\n  \"%S%\"}`, `{\"token\":\n  \"` + m + `\"}`},
		{"name and value pair", `{\"name\":\"DB_PASSWORD\",\"value\":\"%S%\"}`, `{\"name\":\"DB_PASSWORD\",\"value\":\"` + m + `\"}`},
		{"name and value pair deeper", `{\\\"name\\\":\\\"DB_PASSWORD\\\",\\\"value\\\":\\\"%S%\\\"}`, `{\\\"name\\\":\\\"DB_PASSWORD\\\",\\\"value\\\":\\\"` + m + `\\\"}`},
		{"quote inside the value", `{\"password\":\"%S%\\\"%K%\",\"user\":\"bob\"}`, `{\"password\":\"` + m + `\",\"user\":\"bob\"}`},
		{"value ending in a backslash", `{\"password\":\"%S%\\\\\",\"user\":\"bob\"}`, `{\"password\":\"` + m + `\",\"user\":\"bob\"}`},
		{"value with a written newline", `{\"password\":\"%S%\n%K%\"}`, `{\"password\":\"` + m + `\"}`},
		{"no closing quote", "{\\\"password\\\":\\\"%S% %K%\r\nnext line", "{\\\"password\\\":\\\"" + m + "\r\nnext line"},
		{"only a shallower quote", `{\\\"password\\\":\\\"%S%\"} %K%`, `{\\\"password\\\":\\\"` + m},
		{"mixed depth value quote", `{\"password\":\\\"%S%\\\"}`, `{\"password\":` + m},
		{"plain value quote", `\"password\": "%S% %K%"`, `\"password\": "` + m + `"`},
		{"number", `{\"password\": 1234567}`, `{\"password\": ` + m + `}`},
		{"array", `{\"tokens\": [\"%S%]\", \"%K%\"], \"a\":1}`, `{\"tokens\": [` + m + `], \"a\":1}`},
		{"two secrets", `{\"password\":\"%S%\",\"api_key\":\"%K%\"}`, `{\"password\":\"` + m + `\",\"api_key\":\"` + m + `\"}`},
		{"plain and escaped", `password=%S% body={\"token\":\"%K%\"}`, `password=` + m + ` body={\"token\":\"` + m + `\"}`},
		{"escaped inside a plain secret", `"secret": "{\"password\": \"%S%\"}"`, `"secret": "` + m + `"`},
		{"expanded form", `{\"DB_PASSWORD\":{\"value\":\"%S%\"}}`, `{\"DB_PASSWORD\":{\"value\":\"` + m + `\"}}`},
		{"NUL and invalid UTF-8", "{\\\"password\\\":\\\"%S%\x00\xff\\\"}", "{\\\"password\\\":\\\"" + m + "\\\"}"},
		{"quoted text around escaped JSON", `parse '{\"password\":\"%S%\"}': invalid`, `parse '{\"password\":\"` + m + `\"}': ` + m},
		{"secret holds a quote and a colon", `parse '{\"password\":\"%S%':%K%\"}': invalid`, `parse '{\"password\":\"` + m + `}': invalid`},
		{"secret holds a quote and an equals sign", `parse '{\"password\":\"%S%'=%K%\"}': invalid`, `parse '{\"password\":\"` + m + `}': invalid`},
		{"colon in the name", `{\"Smtp:Password\":\"%S%\"}`, `{\"Smtp:Password\":\"` + m + `\"}`},
		{"colon in a harmless name", `{\"image:tag\":\"v1\",\"url\":\"https://h/x\"}`, ""},
		{"deeper name inside the pair", `{\"name\":\"DB_PASSWORD\",\"description\":\"{\\\"name\\\":\\\"db\\\"}\",\"value\":\"%S%\"}`, `{\"name\":\"DB_PASSWORD\",\"description\":\"{\\\"name\\\":\\\"db\\\"}\",\"value\":\"` + m + `\"}`},
		{"deeper sensitive and harmless names inside the pair", `{\"name\":\"DB_PASSWORD\",\"d\":\"{\\\"name\\\":\\\"TOKEN\\\",\\\"name\\\":\\\"db\\\"}\",\"value\":\"%S%\"}`, `{\"name\":\"DB_PASSWORD\",\"d\":\"{\\\"name\\\":\\\"TOKEN\\\",\\\"name\\\":\\\"db\\\"}\",\"value\":\"` + m + `\"}`},
		{"sibling key after the name", `{\"name\":\"DB_PASSWORD\",\"key\":\"k\",\"value\":\"%S%\"}`, `{\"name\":\"DB_PASSWORD\",\"key\":\"` + m + `\",\"value\":\"` + m + `\"}`},
		{"next entry of a list", `[{\"key\":\"DB_PASSWORD\",\"value\":\"%S%\"},{\"key\":\"LOG\",\"value\":\"debug\"}]`, `[{\"key\":\"DB_PASSWORD\",\"value\":\"` + m + `\"},{\"key\":\"LOG\",\"value\":\"debug\"}]`},
		{"harmless name ends the pair", `{\"name\":\"DB_PASSWORD\",\"name\":\"LOG\",\"value\":\"debug\"}`, ""},
		{"single quoted value", `{\"password\": '%S%'}`, `{\"password\": ` + m},
		{"value in parentheses", `\"password\": (%S%), \"user\": \"bob\"`, `\"password\": ` + m + `\"user\": \"bob\"`},
		{"word before the value", `\"password\": Bearer %S%\"`, `\"password\": ` + m + `\"`},
		{"negative number", `{\"password\": -1.5e3, \"user\": \"bob\"}`, `{\"password\": ` + m + `, \"user\": \"bob\"}`},
		{"tilde", `{\"password\": ~}`, ""},
		{"nested arrays", `{\"passwords\":[[\"a]\"],[\"%S%\"]], \"a\":1}`, `{\"passwords\":[` + m + `], \"a\":1}`},
		{"list holding a block opener", "\\\"tokens\\\": [[a] {\\\\\\\"DB_PASSWORD\\\\\\\": {\n    \"value\": \"%S%\"\n}}", "\\\"tokens\\\": [" + m + "\n    \"value\": \"" + m + "\"\n}}"},
		{"bare value holding a deeper key", `\"password\": x \\\"password\\\": \"name\":\,y `, `\"password\": ` + m},
		{"harmless", `{\"user\": \"bob\", \"role\": \"viewer\"}`, ""},
		{"empty value", `{\"password\": \"\"}`, ""},
		{"null", `{\"password\": null}`, ""},
		{"null before a written newline", `{\"password\": null\n}`, ""},
		{"already masked without quotes", `{\"password\": [MASKED]}`, ""},
		{"already masked", `{\"password\": \"[MASKED]\"}`, ""},
		{"key without a value", `invalid \"password\" field`, ""},
		{"backslashes only", `a\\\\b \" \\`, ""},
	})
}

// The literal marker goes with the text glued to it, and the result counts as
// one: runRedactCases cannot say that.
func TestRedactTextGluedToTheMarker(t *testing.T) {
	const m = maskToken
	for in, want := range map[string]string{
		`{\"password\": [MASKED]` + nestPW + `}`:   `{\"password\": ` + m,
		`{\"password\": [MASKED]` + nestPW + `\"}`: `{\"password\": ` + m + `\"}`,

		`{\"password\": [MASKED][MASKED]` + nestPW + `\"}`: `{\"password\": ` + m + `\"}`,
		`{\"password\": [MASKED]'` + nestPW + `'\"}`:       `{\"password\": ` + m + `\"}`,
		`{\"password\": [MASKED](` + nestPW + `\"}`:        `{\"password\": ` + m + `\"}`,
		`{\"password\": [MASKED],` + nestPW + `\"}`:        `{\"password\": ` + m + `\"}`,
	} {
		if out, n := Redact(in); out != want || n != 1 {
			t.Errorf("Redact(%q) = (%q, %d), want (%q, 1)", in, out, n, want)
		}
	}
}

// The marker alone, with the punctuation that ends a value, is left as it is.
func TestRedactKeepsTextAfterTheMarker(t *testing.T) {
	for _, in := range []string{
		`{\"password\": [MASKED]}`, `{\"password\": [MASKED], \"user\": \"bob\"}`,
		`{\"password\": [MASKED],\"user\": \"bob\"}`, `{\"password\": [MASKED][MASKED]}`,
		`"{\"password\": [MASKED]" ok`, `\"password\": [MASKED] ok`, `(\"password\": [MASKED]) ok`,
	} {
		if out, n := Redact(in); out != in || n != 0 {
			t.Errorf("Redact(%q) = (%q, %d), want it unchanged", in, out, n)
		}
	}
}

func TestRedactExpandedVariable(t *testing.T) {
	const m = maskToken
	runRedactCases(t, []redactCase{
		{"plain", "DB_PASSWORD:\n  value: %S%\n", "DB_PASSWORD:\n  value: " + m + "\n"},
		{"comment after a constant", "password:\n  value: null # {\\\"token\\\":\\\"%S%\\\"}\n    x", "password:\n  value: null # {\\\"token\\\":\\\"" + m + "\\\"}\n    " + m},
		{"quoted", "DB_PASSWORD:\n  value: \"%S% %K%\"\n", "DB_PASSWORD:\n  value: \"" + m + "\"\n"},
		{"escaped quote", "password:\n  value: \"a\\\"%S%\"\n", "password:\n  value: \"" + m + "\"\n"},
		{"single quoted", "DB_PASSWORD:\n  value: 'a''%S%'\n", "DB_PASSWORD:\n  value: '" + m + "'\n"},
		{"unclosed quote", "DB_PASSWORD:\n  value: \"%S%\nx: 1", "DB_PASSWORD:\n  value: \"" + m + "\nx: 1"},
		{"quoted over lines", "DB_PASSWORD:\n  value: \"%S%\n    %K%\"\nx: 1", "DB_PASSWORD:\n  value: \"" + m + "\nx: 1"},
		{"plain over lines", "DB_PASSWORD:\n  value: %S%\n    %K%\nx: 1", "DB_PASSWORD:\n  value: " + m + "\nx: 1"},
		{"value on the next line", "DB_PASSWORD:\n  value:\n    %S%\nx: 1", "DB_PASSWORD:\n  value:\n    " + m + "\nx: 1"},
		{"comment then value", "password:  # c\n  value: # c\n    %S%\n", "password:  " + m + " c\n  value: # c\n    " + m + "\n"},
		{"trailing comment", "password:\n  value: %S% # rotate\n", "password:\n  value: " + m + " # rotate\n"},
		{"punctuation in a plain value", "password:\n  value: ab;%S% (%K%)\n", "password:\n  value: " + m + "\n"},
		{"anchor", "password: &p\n  value: &v %S%\n", "password: &p\n  value: " + m + "\n"},
		{"description first", "DB_PASSWORD:\n  description: \"Database\"\n  value: %S%\n", "DB_PASSWORD:\n  description: \"Database\"\n  value: " + m + "\n"},
		{"upper case", "DB_PASSWORD:\n  VALUE: %S%\n", "DB_PASSWORD:\n  VALUE: " + m + "\n"},
		{"diff", "   DEPLOY_TOKEN:\n-    value: \"%S%\"\n+    value: \"%K%\"\n", "   DEPLOY_TOKEN:\n-    value: \"" + m + "\"\n+    value: \"" + m + "\"\n"},
		{"diff without a final newline", "   TOKEN:\n-    value: %S%\n\\ No newline at end of file\n+    value: %K%\n", "   TOKEN:\n-    value: " + m + "\n\\ No newline at end of file\n+    value: " + m + "\n"},
		{"block scalar", "+  SIGNING_KEY:\n+    value: |\n+      %S%\n+\n+      %K%\n+next: 1\n", "+  SIGNING_KEY:\n+    value: |\n+      " + m + "\n+next: 1\n"},
		{"folded block scalar", "password:\n  value: >-\n    %S%\n  a: 1\n", "password:\n  value: >-\n    " + m + "\n  a: 1\n"},
		{"context header, added body", " password:\n   value: |\n+    %S%\n", " password:\n   value: |\n+    " + m + "\n"},
		{"walrus with a space", `cookies := []*http.Cookie{{Name: "name", Value: "value"}}`, ""},
		{"two variables", "DB_PASSWORD:\n  value: %S%\nLOG_LEVEL:\n  value: debug\n", "DB_PASSWORD:\n  value: " + m + "\nLOG_LEVEL:\n  value: debug\n"},
		{"blank and comment lines", "password:\n\n# note\n  value: %S%\n", "password:\n\n# note\n  value: " + m + "\n"},
		{"list under the parent", "  passwords:\n  - value: %S%\n  - value: %K%\n  a: 1\n", "  passwords:\n  - value: " + m + "\n  - value: " + m + "\n  a: 1\n"},
		{"nested parents", "secrets:\n  token:\n    value: %S%\n  value: %K%\n", "secrets:\n  token:\n    value: " + m + "\n  value: " + m + "\n"},
		{"tabs", "\tpassword:\n  \t\tvalue: %S%\n", "\tpassword:\n  \t\tvalue: " + m + "\n"},
		{"CRLF", "password:\r\n  value: %S%\r\n", "password:\r\n  value: " + m + "\r\n"},
		{"trace prefix", "2026-12-22T10:00:00.000000Z 01O password:\n2026-12-22T10:00:00.000001Z 01O   value: %S%\n2026-12-22T10:00:00.000002Z 01O stage: a\n", "2026-12-22T10:00:00.000000Z 01O password:\n2026-12-22T10:00:00.000001Z 01O   value: " + m + "\n2026-12-22T10:00:00.000002Z 01O stage: a\n"},
		{"flow on one line", "password: {value: %S%}", "password: {value: " + m},
		{"JSON", "{\n  \"DB_PASSWORD\": {\n    \"value\": \"%S%\"\n  }\n}", "{\n  \"DB_PASSWORD\": {\n    \"value\": \"" + m + "\"\n  }\n}"},
		{"dotted parent", "db.password:\n  value: %S%\n", "db.password:\n  value: " + m + "\n"},
		{"dotted harmless parent", "db.host:\n  value: debug\n", ""},
		{"tag then anchor", "password: !!map &p\n  value: %S%\n", "password: " + m + " &p\n  value: " + m + "\n"},
		{"anchor then tag", "password: &p !!map\n  value: %S%\n", "password: &p !!map\n  value: " + m + "\n"},
		{"brace on the next line", "\"DB_PASSWORD\":\n{\n  \"value\": \"%S%\"\n}", "\"DB_PASSWORD\":\n{\n  \"value\": \"" + m + "\"\n}"},
		{"bracket on the next line", "  \"DB_PASSWORD\":\n  [\n    {\"value\": \"%S%\"}\n  ]", "  \"DB_PASSWORD\":\n  [\n    {\"value\": \"" + m + "\"}\n  ]"},
		{"harmless after the brace block", "\"DB_PASSWORD\":\n{\n}\n\"x\": {\n  \"value\": \"debug\"\n}", ""},
		{"renamed in a diff", "-  DB_PASSWORD:\n+  DB_PW:\n     value: %S%\n", "-  DB_PASSWORD:\n+  DB_PW:\n     value: " + m + "\n"},
		{"renamed in a diff, reverse", "+  DB_PASSWORD:\n-  DB_PW:\n     value: %S%\n", "+  DB_PASSWORD:\n-  DB_PW:\n     value: " + m + "\n"},
		{"shallower parent on the other side of a diff", "-    password:\n+  secrets:\n     value: %S%\n", "-    password:\n+  secrets:\n     value: " + m + "\n"},
		{"context line ends a removed block", "-  password:\n   LOG_LEVEL:\n     value: debug\n", ""},
		{"constant with a deeper line", "password:\n  value: null\n    %S%\nx: 1", "password:\n  value: null\n    " + m + "\nx: 1"},
		{"marker with a deeper line", "password:\n  value: [MASKED]\n    %S%\nx: 1", "password:\n  value: [MASKED]\n    " + m + "\nx: 1"},
		{"same indent stays", "password:\nvalue: debug\n", ""},
		{"smaller indent stays", "  password:\nvalue: debug\n", ""},
		{"after the block stays", "password:\n  a: 1\nb:\n  value: debug\n", ""},
		{"hunk boundary ends the block", "   password:\n@@ -9,3 +9,3 @@\n+    value: debug\n", ""},
		{"secret reference", "password:\n  secretKeyRef:\n    name: shop-db\n    optional: false\n", ""},
		{"value from", "password:\n  valueFrom:\n    name: shop-db\n", ""},
		{"constants", "password:\n  value: null\n  expand:\n    value: false\n", ""},
		{"empty", "password:\n  value: \"\"\n", ""},
		{"harmless parent", "LOG_LEVEL:\n  value: debug\n", ""},
	})
}

// A block of bare "value:" lines, each deeper than the last, read its body once
// per line: 16x the text took 55x. The linearity rows compare 4x only, where
// that is too close to their bound.
func TestRedactBareStaircaseIsLinear(t *testing.T) {
	mib := 1 << 20
	if raceEnabled {
		mib /= 4
	}
	checkGrowth(t, staircaseOf("value:", mib/4), staircaseOf("value:", 4*mib), 28, 50*time.Millisecond)
}

func TestRedactJSONInsideQuotes(t *testing.T) {
	const m = maskToken
	runRedactCases(t, []redactCase{
		{"single quotes and colon", `parse '{"password":"%S%"}': invalid`, `parse '{"password":"` + m + `"}': ` + m},
		{"single quotes and equals", `parse '{"password":"%S%"}'= invalid`, `parse '{"password":"` + m + `"}'= ` + m},
		{"backticks", "parse `{\"password\":\"%S%\"}`: invalid", "parse `{\"password\":\"" + m + "\"}`: invalid"},
		{"double quotes around single", `parse "{'password':'%S%'}": invalid`, `parse "{'password':'` + m + `'}": ` + m},
		{"secret holds the quote and colon", `parse '{"password":"%S%':tail"}': invalid`, `parse '{"password":"` + m + `"}': invalid`},
		{"name and value pair", `'{"name":"DB_PASSWORD","value":"%S%"}': bad`, `'{"name":"DB_PASSWORD","value":"` + m + `"}': ` + m},
		{"value under a parent", `'{"password":{"value":"%S%"}}': bad`, `'{"password":{"value":"` + m + `"}}': ` + m},
		{"element", `'<password>%S%</password>': bad`, `'<password>` + m + `</password>': ` + m},
		{"assignment", `'login token=%S%': bad`, `'login token=` + m + `': ` + m},
		{"quotes in quotes", `'x "a password=%S%": y': z`, `'x "a password=` + m + `": ` + m + `': ` + m},
		{"the next name ends the pair", `'{"name":"DB_PASSWORD"},{"name":"x","value":"bob"}': bad`, `'{"name":"DB_PASSWORD"},{"name":"x","value":"bob"}': ` + m},
		{"null stays", `'{"password":null}': bad`, `'{"password":null}': ` + m},
		{"escaped quote in the value", `parse '{"password":"ab\"%S%"}': invalid`, `parse '{"password":"` + m + `"}': ` + m},
		{"escaped quote in a paired value", `'{"name":"DB_PASSWORD","value":"ab\"%S%"}': bad`, `'{"name":"DB_PASSWORD","value":"` + m + `"}': ` + m},
		{"harmless name", `'name': bob`, ""},
		{"harmless json", `'{"user":"bob"}': invalid`, ""},
		{"separator at the closing quote", `set 'password=': retry, don't`, `set 'password=': ` + m + `, don't`},
	})
}

func TestInlineRedactsBlocksBeforeFlattening(t *testing.T) {
	const m = maskToken
	pem := "-----BEGIN RSA PRIVATE" + " KEY-----\n" + nestKey + "\n-----END RSA PRIVATE" + " KEY-----"
	tests := []struct {
		name, in, want string
		n              int
	}{
		{"expanded variable", "DB_PASSWORD:\n  value: %S%", "DB_PASSWORD:   " + m + " " + m, 2},
		{"block scalar", "password: |\n  %S%\n  %K%\nnext", "password: |   " + m + " next", 1},
		{"private key", "key:\n" + pem + "\nok", "key: " + m + " ok", 1},
		{"key over its value", "password:\n  %S%", "password:   " + m, 1},
		{"hit by both", "TOKEN=%S%\nok", "TOKEN=" + m + " ok", 1},
		{"header to the end", "authorization: x\n%S%", m, 1},
		{"cue inside a block", "password: |\n  token=\n%S%", "password: |   " + m + " " + m, 2},
		{"literal marker", "[MASKED]\nDB_PASSWORD:\n  value: %S%", m + " DB_PASSWORD:   " + m + " " + m, 2},
		{"already masked", "password: [MASKED]\n[[MASKED]]", "password: [MASKED] [[MASKED]]", 0},
	}
	r := strings.NewReplacer("%S%", nestPW, "%K%", nestKey)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, n := cleanAndRedactInline(r.Replace(tt.in))
			if got != tt.want || n != tt.n {
				t.Errorf("cleanAndRedactInline = (%q, %d), want (%q, %d)", got, n, tt.want, tt.n)
			}
		})
	}
}
