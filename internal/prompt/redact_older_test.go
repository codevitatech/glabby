package prompt

import (
	"strings"
	"testing"
)

// The forms of #292. SEC is the planted secret.

var olderForms = []string{
	// code spans
	"run `DB_PASSWORD=SEC` first",
	"run `export API_TOKEN=SEC` first",
	"`token: SEC`: bad",
	"`password=\"SEC\"` set",
	"`password: \"ab\\\"SEC\"` set",
	"see `--password=SEC`.",
	"`client_secret=[MASKED]SEC`",
	"`DB_PASSWORD=SEC",
	// lists
	`{"passwords":["SEC","y"]}`,
	`{"passwords":["y","SEC"]}`,
	`{"passwords": ["y", "SEC"]}`,
	`{"tokens":[["y"],["SEC"]]}`,
	`{"tokens":[{"id":1},"SEC"]}`,
	`{"tokens":[{"secrets":["SEC"]}]}`,
	`'passwords': ['SEC']`,
	"\"passwords\": [\n  \"y\",\n  \"SEC\"\n]",
	"\"passwords\":\n[\n  \"SEC\"\n]",
	`{"passwords":["ab\"SEC"]}`,
	`{"passwords":["[MASKED]SEC"]}`,
	`{"passwords":["SEC`,
	// tags
	"password: !!str SEC",
	"password: !vault SEC",
	`password: !!str "SEC"`,
	`password: !!str "ab\"SEC"`,
	`"password": !!str SEC`,
	"DB_PASSWORD: &a !!str SEC",
	// values before their names
	`{"value":"SEC","name":"DB_PASSWORD"}`,
	`{"value": "SEC", "name": "DB_PASSWORD"}`,
	`{"value":"ab\"SEC","name":"DB_PASSWORD"}`,
	`{"value":"SEC","key":"API_TOKEN"}`,
	`{"value":"SEC","meta":{"a":"}"},"name":"DB_PASSWORD"}`,
	`[{"name":"LOG_LEVEL"},{"value":"SEC","name":"DB_PASSWORD"}]`,
	"{\n  \"value\": \"SEC\",\n  \"name\": \"DB_PASSWORD\"\n}",
	`{value: SEC, name: DB_PASSWORD}`,
	`{Value: "SEC", Name: "DB_PASSWORD"}`,
	"- value: SEC\n  name: DB_PASSWORD",
	"- value: \"SEC\"\n  name: \"DB_PASSWORD\"",
	"env:\n  - value: SEC\n    name: DB_PASSWORD",
	"  value: SEC\n  name: DB_PASSWORD",
	"- value: |\n    SEC\n  name: DB_PASSWORD",
	"- value:\n    SEC\n  name: DB_PASSWORD",
	"- value: SEC\n  # why\n  description: x\n  name: DB_PASSWORD",
	// values before their names, with names between them
	`{"value":"SEC","labels":{"key":"api_token"},"name":"DB_PASSWORD"}`,
	`{"value":"SEC","description":"key: token","name":"DB_PASSWORD"}`,
	"func a() {\n- value: |\n    SEC\n  name: DB_PASSWORD",
	// tags before a dotted or glued value
	"password: !!str aB3.SEC",
	"password: !!str [MASKED]SEC",
	// short names count in these rules too
	"run `DB_PWD=SEC` first",
	"error: bad db.pwd: SEC",
	`"ENV DB_PWD SEC"`,
	// dotted keys
	"error: bad db.password: SEC",
	"db.password: SEC",
	`invalid app.secret: "SEC" given`,
	"set spring.datasource.password: SEC, then retry",
	// ENV inside quotes
	`"ENV DB_PASS SEC"`,
	`run: 'ENV API_TOKEN SEC'`,
	`["ENV DB_PASS SEC"]`,
	`"ENV DB_PASS \"SEC\""`,
	`{"cmd":"\"ENV DB_PASS SEC\""}`,
	`"ENV DB_PASS SEC`,
}

// olderDiffForms carry their own diff markers.
var olderDiffForms = []string{
	" \"passwords\": [\n-  \"SEC\"],\n+  \"y\"],",
	" \"passwords\": [\n-  \"y\"],\n+  \"SEC\"],",
	"-- value: SEC\n+- value: y\n   name: DB_PASSWORD",
	"   - value: SEC\n     name: DB_PASSWORD",
	"-    value: SEC\n+    value: y\n     name: DB_PASSWORD",
}

func TestRedactOlderForms(t *testing.T) {
	const stamp = "2026-12-22T10:00:00.000000Z 01O "
	for i, c := range append(append([]string{}, olderForms...), olderDiffForms...) {
		prefixes := []string{"", "+", "-", stamp}
		if i >= len(olderForms) {
			prefixes = []string{"", stamp}
		}
		for _, prefix := range prefixes {
			in := strings.ReplaceAll(c, "SEC", secretSEC)
			lines := strings.Split(in, "\n")
			for i := range lines {
				lines[i] = prefix + lines[i]
			}
			in = strings.Join(lines, "\n")
			out, _ := Redact(in)
			if secretSurvives(out, secretSEC) {
				t.Errorf("Redact(%q) = %q shows the secret", in, out)
			}
			assertExtraOnlyAdds(t, in)
			if got, _ := cleanAndRedactInline(in); secretSurvives(got, secretSEC) {
				t.Errorf("cleanAndRedactInline(%q) = %q shows the secret", in, got)
			}
		}
	}
}

func TestOlderFormsStayReadable(t *testing.T) {
	assertReadable(t, []string{
		"`token`: the name",
		"the `password:` field",
		"`t.token = tok`",
		"`token := os.Getenv(\"X\")`",
		"`password: true`",
		`[]string{"password","token"}`,
		`{"required":["password"]}`,
		`{"required": ["password", "token"], "names": ["x"]}`,
		`"tokens": []`,
		`{"tokens":[{"id":"abc","kind":"ci"}]}`,
		"\"tokens\": [\nthe list of \"tokens\" is cut",
		"level: !!str debug",
		`{"value":"debug","name":"LOG_LEVEL"}`,
		`{"value":"debug"},{"name":"DB_PASSWORD"}`,
		`{"a":{"value":"debug"},"name":"DB_PASSWORD"}`,
		"if x {\n  value == y\n  value := z\n  name = \"token\"\n}",
		"- value: debug\n  name: LOG_LEVEL",
		"- value: debug\n- name: DB_PASSWORD",
		"- name: LOG_LEVEL\n  value: debug\n- name: DB_PASSWORD",
		"value: debug\nother:\n  name: DB_PASSWORD",
		`strings.Repeat("password:&", mib/10)`,
		"t.token = tok",
		"self.token: str",
		"then self.token: value",
		"user.token: string",
		"c.Token: tok",
		"see auth.go: line 3",
		`"ENV LOG_LEVEL debug"`,
		`"ENV is required"`,
	})
}

// What the variable pass masks of these is left as it is.
func TestOlderRulesAddNothingHere(t *testing.T) {
	for _, in := range []string{
		`"tokens": 5`, "password: !reference [.vars, password]",
		`strings.Repeat("password:!!str,", mib/12)`,
		`strings.Repeat("token=!x;", mib/9)`,
		"const hasToken = !user && ready",
		"a := {\n- key: env\n  value: staging\n  valueFrom:\n    secretKeyRef:\n      key: db-password",
		"  env: {\n  - key: env\n    value: staging\n@@ -1 +1 @@\n    key: db-password",
	} {
		want, _ := redactPasses(in, maskToken, false)
		if got, _ := Redact(in); got != want {
			t.Errorf("Redact(%q) = %q, want %q", in, got, want)
		}
	}
}

// A directory beside a short password stays readable, the password does not.
// A span of the older rules that starts at the directory must not take the
// password's mask with it (#292).
func TestOlderSpansKeepShortPasswordsHidden(t *testing.T) {
	var cases []string
	for _, sep := range []string{";", "&&", "\n", " ", ",", "|"} {
		cases = append(cases,
			`"ENV PWD /app`+sep+`DB_PWD=SEC"`,
			`{"cmd":"ENV PWD /srv/app`+sep+`dbPwd=SEC"}`,
			"`pwd=\"/app"+sep+"DB_PWD=SEC\"`",
			`"ENV PWD /app`+sep+`dbPwd:SEC"`,
		)
	}
	assertHidesSEC(t, cases)
	assertReadable(t, []string{`PWD="/app/x"`, `"ENV PWD /app/x"`, "`pwd=\"/app/x\"`"})
}
