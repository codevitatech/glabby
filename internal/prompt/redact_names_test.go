package prompt

import (
	"math/rand/v2"
	"strings"
	"testing"
)

const hex64 = rndHex

func checkUnchanged(t *testing.T, inputs ...string) {
	t.Helper()
	for _, in := range inputs {
		if got, count := Redact(in); got != in || count != 0 {
			t.Errorf("Redact(%q) = (%q, %d), want unchanged", in, got, count)
		}
	}
}

// checkGone fails when the secret of a case survives; a case is input, secret.
func checkGone(t *testing.T, cases ...[2]string) {
	t.Helper()
	for _, c := range cases {
		if got, count := Redact(c[0]); strings.Contains(got, c[1]) || count == 0 {
			t.Errorf("Redact(%q) = (%q, %d); %q survived", c[0], got, count, c[1])
		}
	}
}

func TestLongNamesStayReadable(t *testing.T) {
	checkUnchanged(t,
		"--- FAIL: TestRelativeXDGStateHomeIsIgnoredWithoutHome (0.00s)",
		"NoSuchBeanDefinitionExceptionInApplicationContextConfiguration",
		`{"codex", "--dangerously-bypass-approvals-and-sandbox"}`,
		"build:production-with-very-long-target-name-for-web",
		"'build:production-with-very-long-target-name-for-web': x",
		"acme-checkout-service-integration-fixtures-3.2.0.jar",
	)
}

func TestLongNameLimits(t *testing.T) {
	long := []string{
		"TestRelativeXDGStateHomeIsIgnoredWithoutHome",
		"XMLServer-handles-requests-with-long-names",
		"release-2024-candidate-pipeline-for-the-backend",
		"oauth2-proxy-configuration-template-for-staging",
		"one-name-with-exactly-twenty-abcdefghijabcdefghij-letters",
	}
	for _, run := range long {
		if !isLongName(run) {
			t.Errorf("isLongName(%q) = false", run)
		}
	}
	random := map[string]string{
		"plus":                 "production-database-configuration+template",
		"equals":               "production-database-configuration=template",
		"two words":            "internationalization-characteristically",
		"short average":        "go-to-the-end-of-it-and-set-up-the-new-job-for-all",
		"word above 20":        "a-very-abcdefghijabcdefghija-name-for-deployment",
		"five digits":          "release-candidate-12345-pipeline-for-backend",
		"two touching digits":  "release-candidate1-pipeline2-for-backend-service",
		"no vowel":             "production-database-configuration-bcdf-template",
		"five consonants":      "production-database-configuration-abcdfge-template",
		"name and random tail": "ProductionDatabasePasswordForBilling9x7Qv2",
		"digits only":          "1234-5678-9012-3456-7890-1234-5678-9012-34",
	}
	for name, run := range random {
		if isLongName(run) {
			t.Errorf("%s: isLongName(%q) = true", name, run)
		}
	}
}

func TestLongNameRuleKeepsRandomSecretsMasked(t *testing.T) {
	const (
		lower  = "abcdefghijklmnopqrstuvwxyz"
		upper  = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
		digits = "0123456789"
	)
	alphabets := []struct {
		name, chars string
		allowed     int
	}{
		{"hex", digits + "abcdef", 0},
		{"base32 upper", upper + "234567", 0},
		{"base32 lower", lower + "234567", 0},
		{"base62", lower + upper + digits, 0},
		{"base64", lower + upper + digits + "+/", 0},
		{"base64url", lower + upper + digits + "-_", 0},
		{"lower", lower, 0},
		{"lower digits", lower + digits, 0},
		{"mixed letters", lower + upper, 10},
	}
	r := rand.New(rand.NewPCG(284, 277)) //nolint:gosec // a fixed seed, so a failure repeats
	for _, a := range alphabets {
		for _, n := range []int{40, 48, 64} {
			if found := countLongNames(r, a.chars, n); found > a.allowed {
				t.Errorf("%s, %d characters: %d long names, want at most %d", a.name, n, found, a.allowed)
			}
		}
	}
}

// countLongNames counts the long names among 2 000 random strings of n chars.
func countLongNames(r *rand.Rand, chars string, n int) int {
	found := 0
	run := make([]byte, n)
	for range 2000 {
		for i := range run {
			run[i] = chars[r.IntN(len(chars))]
		}
		if isLongName(string(run)) {
			found++
		}
	}
	return found
}

// checkShown fails when the text of a case is hidden; a case is input, text.
func checkShown(t *testing.T, cases ...[2]string) {
	t.Helper()
	for _, c := range cases {
		if got, _ := Redact(c[0]); !strings.Contains(got, c[1]) {
			t.Errorf("Redact(%q) = %q; lost %q", c[0], got, c[1])
		}
	}
}

// The text between quotes before a colon is read by a scan of its own.
func TestReadableTextStaysReadableInQuotes(t *testing.T) {
	checkShown(t,
		[2]string{`parse '{Key: "env"}': invalid`, `{Key: "env"}`},
		[2]string{`parse '{"keys": "enter"}': invalid`, `"keys": "enter"`},
		[2]string{`parse 'keyStart := start + 1': invalid`, "keyStart := start + 1"},
		[2]string{`parse 's[keyStart:keyEnd]': invalid`, "s[keyStart:keyEnd]"},
	)
}

func TestBareKeyNamesStayReadable(t *testing.T) {
	checkUnchanged(t,
		`fields: []form.Field{{Key: "env", Label: "Environment"}},`,
		`{\"key\": \"env\", \"keys\": \"checkout.title\"}`,
		"- key: env",
		"+  - key: env",
		"-key: env",
		"key: $CI_COMMIT_REF_SLUG",
		`key: "${CI_COMMIT_REF_SLUG}"`,
		"key: postgres-password",
		"key: database-password",
		`"key": "checkout.title"`,
		`"keys": "enter"`,
		"password:\n  secretKeyRef:\n    name: shop-db\n    key: database-password",
		"key: hunter2", // accepted: under 8 characters
		"Keys: ab9",
		"key: vpc-id-gw", // 8 to 15 characters without a digit need no words
	)
}

func TestBareKeyStillMasksSecretLooking(t *testing.T) {
	checkGone(t,
		[2]string{"key: hunter22", "hunter22"},
		[2]string{"key: x9Qv7Lm2Pq8Rt4Wz", "x9Qv7Lm2Pq8Rt4Wz"},
		[2]string{"key: kJhGfDsQwRtYpLkZ", "kJhGfDsQwRtYpLkZ"},
		[2]string{"key: correcthorse9", "correcthorse9"},
		[2]string{"key: Tr!ckyPassword", "Tr!ckyPassword"},
		[2]string{"key: database+password+words", "database+password"},
		[2]string{`key: "correct horse battery"`, "horse"},
		[2]string{"key: qzvkxhtrbnmplkjh", "qzvkxhtrbnmplkjh"},
		[2]string{"key: $s3cretValue99", "s3cretValue99"},
		[2]string{`key: "ab\"s3cretValue99"`, "s3cretValue99"},
		[2]string{`'{"key": "x9Qv7Lm2Pq8"}': x`, "x9Qv7Lm2Pq8"},
		[2]string{`'{key: "ab\"s3cretValue99"}': x`, "s3cretValue99"},
		[2]string{`{\"key\": \"x9Qv7Lm2Pq8\"}`, "x9Qv7Lm2Pq8"},
		[2]string{`{\"key\": \"ab\\\"s3cretValue99\"}`, "s3cretValue99"},
		[2]string{"KEY=x", "x"},
		[2]string{"KEY1=x", "x"},
		[2]string{"api_key: abc", "abc"},
		[2]string{"tls.key: abc9", "abc9"},
		[2]string{"tool --key=abc", "abc"},
		[2]string{"tool -key=abc", "abc"},
		[2]string{"--key=abc", "abc"},
		[2]string{"tool --key abc", "abc"},
		[2]string{`m["key"] = "abc"`, "abc"},
		[2]string{"key: |\n  s3cretlongvalue", "s3cretlongvalue"},
		[2]string{"key:\n  value: abc", "abc"},
		[2]string{"key: glpat-abc", "glpat-abc"},
		[2]string{"key: u:pw@h", "pw"},
		[2]string{"- name: DB_PASSWORD\n  key: hunter2", "hunter2"},
		[2]string{`{"name": "DB_PASSWORD", "key": "hunter2"}`, "hunter2"},
		[2]string{`'{"name": "DB_PASSWORD", "key": "hunter2"}': x`, "hunter2"},
		[2]string{`{\"name\": \"DB_PASSWORD\", \"key\": \"hunter2\"}`, "hunter2"},
		[2]string{"- name: DB_PASSWORD\n  key: env\n- name: DB_PASSWORD\n  value: hunter2", "hunter2"},
	)
}

// "API key" with a blank is the same name as API_KEY: the bare key exception
// does not hold there.
func TestQualifiedKeyStaysMasked(t *testing.T) {
	checkGone(t,
		[2]string{"secret key: hunter2", "hunter2"},
		[2]string{"API key: hunter2", "hunter2"},
		[2]string{"access key = correct-horse-battery", "correct-horse"},
		[2]string{"Private   Key: hunter2", "hunter2"},
		[2]string{"token keys: hunter2", "hunter2"},
		[2]string{"password Keys: hunter2", "hunter2"},
		[2]string{"**API** key: hunter2", "hunter2"},
		[2]string{`API "key": "hunter2"`, "hunter2"},
		[2]string{`"API key": "hunter2"`, "hunter2"},
		[2]string{`"API key: hunter2"`, "hunter2"},
		[2]string{`parse 'API key: hunter2': x`, "hunter2"},
		[2]string{`{\"API key\": \"hunter2\"}`, "hunter2"},
		[2]string{`{\"msg\": \"API key: hunter2\"}`, "hunter2"},
		[2]string{`API \"key\": \"hunter2\"`, "hunter2"},
		[2]string{"+secret key: hunter2", "hunter2"},
		[2]string{"-API key: hunter2", "hunter2"},
		[2]string{"2026-12-22T10:00:00.000000Z 01O+Secret Key: hunter2", "hunter2"},
		[2]string{"the" + strings.Repeat(" ", 200) + "key: hunter2", "hunter2"}, // further than the look back: unsure
		// Markdown around the colon: only the stars were ever taken.
		[2]string{"**API key:** hunter2", "key:**"},
	)
	for _, word := range strings.Fields("api secret access private auth encryption signing master ssh license account service client deploy webhook") {
		for _, q := range []string{word, strings.ToUpper(word)} {
			checkGone(t, [2]string{q + " key: hunter2", "hunter2"})
		}
	}
	checkUnchanged(t,
		"Project key: acmesoftwork-tools-x",
		"Project key: acmesoftwork-tools-acmesoft-gitlab-web",
		"component key: 'a-b-c'",
		"cache key: main",
		`{Key: "env"}`,
		"for _, key := range keys {",
		"    - key: env",
		strings.Repeat(" ", 40)+"key: env",
	)
}

func TestDigestUnderSensitiveNameStaysMasked(t *testing.T) {
	phrase := namePhrase
	if !isLongName(phrase) {
		t.Fatalf("isLongName(%q) = false: the cases below prove nothing", phrase)
	}
	checkGone(t,
		[2]string{"password: Bearer sha256:" + hex64, hex64},
		[2]string{"password=(sha256:" + hex64 + ")", hex64},
		[2]string{"password => sha256:" + hex64, hex64},
		[2]string{"token: [ sha256:" + hex64 + " ]", hex64},
		[2]string{"**Password:** Bearer sha256:" + hex64, hex64},
		[2]string{"API key: Bearer sha256:" + hex64, hex64},
		[2]string{"pwd=(sha256:" + hex64, hex64},
		[2]string{"password:\n  - sha256:" + hex64, hex64},
		[2]string{"password: Bearer " + phrase, phrase},
		[2]string{"password=(" + phrase + ")", phrase},
	)
	if got, _ := cleanAndRedact("password: Bearer sha256:" + hex64); strings.Contains(got, hex64) {
		t.Errorf("cleanAndRedact = %q; the digest survived", got)
	}
	checkUnchanged(t,
		"image: x:1@sha256:"+hex64,
		"image: registry.example.test/acme/secret-service:1@sha256:"+hex64,
		"Using docker image sha256:"+hex64+" for registry.example.test/auth/app:1 with digest registry.example.test/auth/app@sha256:"+hex64+" ...",
		"token sha256:"+hex64,
		"latest: digest: sha256:"+hex64,
		"key: production-deployment-cache-for-every-branch-of-it",
		"Project key: acmesoftwork-tools-acmesoft-gitlab-web",
	)
}

// A value that an earlier pass cut off is only a part of a secret.
func TestCutValueStaysMasked(t *testing.T) {
	block := "-----BEGIN RSA PRIVATE" + " KEY-----\nMIIEowIBAAKCAQEA\n"
	for input, secret := range map[string]string{"key: x9Qv7L": "x9Qv7L", "password := hunter": "hunter"} {
		checkGone(t, [2]string{input + block, secret})
		if got, _ := cleanAndRedact(input + block); strings.Contains(got, secret) {
			t.Errorf("cleanAndRedact(%q) = %q; %q survived", input+block, got, secret)
		}
	}
}

func TestGoCodeStaysReadable(t *testing.T) {
	checkUnchanged(t,
		"keyStart := start + 1",
		"name := s[keyStart:keyEnd]",
		"name := f(x)[keyStart:keyEnd]",
		`tokenRe := regexp.MustCompile("[0-9]{40}")`,
		"newSession = func(c *Command) {",
		"newSession := func(c *Command) {",
		"password := hunter", // accepted: letters after a lower case ":="
		`password := f("x")`,
		"token := base64.StdEncoding",
	)
}

func TestGoCodeRuleStillMasks(t *testing.T) {
	checkGone(t,
		[2]string{"DB_PASSWORD := s3cr3tPass", "s3cr3tPass"},
		[2]string{"DB_PASSWORD := hunter", "hunter"},
		[2]string{"Password := hunter", "hunter"},
		[2]string{`password := "hunter2"`, "hunter2"},
		[2]string{"password := s3cr3t", "s3cr3t"},
		[2]string{"password := pa-ss", "pa-ss"},
		[2]string{"password := s3cr3t!(x)", "s3cr3t!"},
		[2]string{`'password := s3cr3t': x`, "s3cr3t"},
		[2]string{"password = hunter", "hunter"},
		[2]string{"password: hunter(2)", "hunter"},
		[2]string{"password: func(x)", "func"},
		[2]string{"[token:abc123]", "abc123"},
		[2]string{"[password:hunter]", "hunter"},
		[2]string{"log [password:hunter]", "hunter"},
		[2]string{"log(password:hunter]", "hunter"},
		[2]string{"s[password:hunter2]", "hunter2"},
		[2]string{"s[password: hunter]", "hunter"},
		[2]string{"s[password:hunter,x]", "hunter"},
	)
}

func TestImageDigestIsNotUserinfo(t *testing.T) {
	sha384, sha512 := hex64+hex64[:32], hex64+hex64
	checkUnchanged(t,
		"FROM golang:1.27.5@sha256:"+hex64,
		"image: registry.example.test:5000/a/b:1.2@sha256:"+hex64,
		`image: "golang:1.27.5-alpine@sha256:`+hex64+`"`,
		"image: a/ci:1.2@sha384:"+sha384,
		"FROM eclipse-temurin:21@sha512:"+sha512,
		"layer sha256:"+hex64+" 1.05MB / 3.79MB",
	)
	checkGone(t,
		[2]string{"bob:hunter2@sha256.example.test", "hunter2"},
		[2]string{"https://bob:hunter2@example.test", "hunter2"},
		[2]string{"https://bob:hunter2@sha256:" + hex64, "hunter2"},
		[2]string{"bob:hunter2@sha256:443", "hunter2"},
		[2]string{"bob:hunter2@sha256:" + hex64[:63], "hunter2"},
		[2]string{"bob:hunter2@sha256:" + hex64 + "a", "hunter2"},
		[2]string{"bob:hun!er2@sha256:" + hex64, "hun!er2"},
		[2]string{"bob:hunter2@sha256:" + hex64 + "x", "hunter2"},
		[2]string{"https://[bob:hunter2@sha256:" + hex64, "hunter2"},
		[2]string{"sha256:" + hex64[:63], hex64[:63]},
		[2]string{"sha256:" + hex64 + "a", hex64},
		[2]string{"sha384:" + hex64, hex64},
		[2]string{"sha1:" + hex64, hex64},
		[2]string{hex64, hex64},
		[2]string{"password: sha256:" + hex64, hex64},
		[2]string{`"token": "sha256:` + hex64 + `"`, hex64},
		[2]string{"tool --password sha256:" + hex64, hex64},
		[2]string{"DB_PASSWORD:\n  value: sha256:" + hex64, hex64},
	)
}
