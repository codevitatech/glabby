package prompt

import (
	"strings"
	"testing"
)

// The shapes the first version of the new rules showed although the older ones
// hid them (#278, #283). SEC is the planted secret.
const secretSEC = "Qz7pLm" + "4xTr9w"

var extraOnlyAddsCases = []string{
	`err="Get \"https://h/api?page=1&token=SEC\": dial tcp"`,
	`\"password=SEC\": retry`,
	`\"token: SEC\": x`,
	`{"password": "C:\", "token": "SEC"}`,
	`set PASS="C:\" & set TOKEN="SEC"`,
	"password:\n  value: \"abc\nexport TOKEN=\"SEC\"",
	" DB_PASSWORD:\n-  value: \"old1\n+  value: \"SEC\n     tail\"",
	"password:\n  value: # token=SEC",
	"password:\n  value: | # token=SEC\n    x",
	`{"name":"DB_PASSWORD","description":"{\"name\":\"db\"}","value":"SEC"}`,
	"- name: DB_PASSWORD # was \\\"key\\\": \\\"x\\\"\n  value: SEC",
	`\"key\": token: SEC`,
	`\"key\": Key="SEC"`,
	"{\"variables\": {\"DB_PASSWORD\": {\n    \"value\": \"SEC\"\n}}}",
	"password:\n  value: x # {\\\"token\\\": \\\"SEC\\\"}",
}

func TestRedactExtraShapes(t *testing.T) {
	for _, c := range extraOnlyAddsCases {
		in := strings.ReplaceAll(c, "SEC", secretSEC)
		out, _ := Redact(in)
		if strings.Contains(out, secretSEC) {
			t.Errorf("Redact(%q) = %q shows the secret", in, out)
		}
		assertExtraOnlyAdds(t, in)
	}
}

// assertExtraOnlyAdds checks that what is hidden without the rules of
// redact_extra.go stays hidden with them: the text between two markers of the
// full result is found, in order, in the result without the extra rules.
func assertExtraOnlyAdds(t *testing.T, in string) {
	t.Helper()
	in = strings.ReplaceAll(in, sentinel, "")
	without, _ := redactPasses(in, sentinel, false)
	with, _ := redactPasses(in, sentinel, true)
	if !onlyHidesMore(without, with) {
		t.Errorf("redact_extra.go shows what was hidden:\n in %q\n without %q\n with %q", in, without, with)
	}
}

func onlyHidesMore(without, with string) bool {
	parts := strings.Split(with, sentinel)
	last := parts[len(parts)-1]
	if len(parts) == 1 {
		return with == without
	}
	if !strings.HasPrefix(without, parts[0]) {
		return false
	}
	rest := without[len(parts[0]):]
	for _, p := range parts[1 : len(parts)-1] {
		i := strings.Index(rest, p)
		if i < 0 {
			return false
		}
		rest = rest[i+len(p):]
	}
	return strings.HasSuffix(rest, last)
}

func TestRedactExtraOnlyAdds(t *testing.T) {
	join := []string{
		"", " ", "\n", "\n  ", "\"", `\"`, `\\\"`, ":", ": ", "=", "password", `\"password\": \"`,
		"value: ", "\npassword:\n  value: ", "https://u:", "@h/", "curl -u a:", " \\\n", "[MASKED]", "|", "# ",
		"glpat-", strings.Repeat("aB3", 9), "-----BEGIN RSA PRIVATE" + " KEY-----",
	}
	for _, a := range join {
		for _, b := range join {
			for _, c := range extraOnlyAddsCases {
				assertExtraOnlyAdds(t, a+b+strings.ReplaceAll(c, "SEC", secretSEC)+b+a)
			}
			assertExtraOnlyAdds(t, a+secretSEC+b+a+b+secretSEC)
		}
	}
}
