package prompt

import (
	"math/rand/v2"
	"strings"
	"testing"
)

// namePhrase is a passphrase of real words that reads as a long name.
const namePhrase = "Correct-Horse-Battery-Staple-Wordy-Sentence"

const mixedDigits = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

// A long name next to a sensitive name stays masked, with or without ":" or "=".
func TestLongNameBesideSecretNameStaysMasked(t *testing.T) {
	if !isLongName(namePhrase) {
		t.Fatalf("isLongName(%q) = false: the cases below prove nothing", namePhrase)
	}
	for _, in := range []string{
		"password: Bearer ", "password=(", "The password is ", "password -> ", "| password | ",
		"machine h login u password ", "CREATE USER a WITH PASSWORD '", `SetPassword("bob", "`,
		`set("api_key", "`, "passwords: a,", "password: ${X:-", "- name: DB_PASSWORD\n  value: ${A:-",
		"IDENTIFIED BY '", "identified by ", "Bearer ", "bearer: ", "password/", "secret/password/",
		"password.", "db_password.", "password\n  ", "password:\n  # the one of the database\n  ",
		"Password:\n// old\n", "2026-12-22T10:00:00.000000Z 01O API_TOKEN\n2026-12-22T10:00:00.000000Z 01O ",
		"+password =\n+# x\n+",
	} {
		checkGone(t, [2]string{in + namePhrase, namePhrase})
	}
	checkUnchanged(t,
		"PASS internal/auth.TestGlabTokenPrecedenceWithExplicitPath (0.00s)",
		"key TestGlabTokenPrecedenceWithExplicitPath",
		"src/auth/TestGlabTokenPrecedenceWithExplicitPath",
		"reset-password/"+namePhrase,
		"the password rules\n"+namePhrase,
		"# password\n\n"+namePhrase,
		"PASS\n"+namePhrase, // the result of a test
		"identified the cause of "+namePhrase,
	)
}

func TestSecretTailOfALongNameStaysMasked(t *testing.T) {
	checkGone(t,
		[2]string{"production-database-admin-password-Summer2026", "Summer2026"},
		[2]string{"production-database-password-kRtQbXmLpWzD", "kRtQbXmLpWzD"},
		[2]string{"production-database-token-for-the-v2abcdef-service", "v2abcdef"},
	)
	checkUnchanged(t,
		"production-database-password-reset-2024-service",
		"oauth2-proxy-configuration-template-for-password-reset",
	)
	r := rand.New(rand.NewPCG(284, 279)) //nolint:gosec // a fixed seed, so a failure repeats
	shown := 0
	for range 2000 {
		tail := make([]byte, 12)
		for i := range tail {
			tail[i] = mixedDigits[r.IntN(len(mixedDigits))]
		}
		if isLongName("production-database-password-" + string(tail)) {
			shown++
		}
	}
	if shown > 100 {
		t.Errorf("%d of 2000 random tails are shown, want at most 100", shown)
	}
}

func TestBareKeyReviewCases(t *testing.T) {
	checkGone(t,
		[2]string{"key: kRtQbXmLpWzD", "kRtQbXmLpWzD"},
		[2]string{"openssl enc \\\n-key=hunter2", "hunter2"},
		[2]string{"[INFO][password:hunter]", "hunter"},
		[2]string{"app[password:hunter]", "hunter"},
		[2]string{"app[db_password:hunter]", "hunter"},
		[2]string{"Endpoint=x;Id=1;Key=hunter2", "hunter2"},
		[2]string{"?a=b&key=CorrectHorse", "CorrectHorse"},
	)
	for _, word := range strings.Fields("TLS SSL GPG PGP RSA AES HMAC decryption shared pre-shared root admin AWS Azure Stripe OpenAI storage recovery activation vault wifi WPA") {
		checkGone(t, [2]string{word + " key: hunter2", "hunter2"})
	}
	for _, in := range []string{"(API) key: ", "[API] key: ", "API: key: "} {
		checkGone(t, [2]string{in + "hunter2", "hunter2"})
	}
	checkUnchanged(t, "key: vpc-id-gw", "-key: env", "s[keyStart:keyEnd]", "s[key:end]", "m[startKey:endKey]", "a && key == b")
}

// The rules of redact_older*.go judge a bare key as the passes do.
func TestBareKeyInCodeSpansAndLists(t *testing.T) {
	checkUnchanged(t,
		"`Key: \"env\"`",
		"the `key: main` cache",
		`"keys": ["enter"]`,
		`{"keys": ["enter", "esc"], "key": ["a"]}`,
		`"keys": [["enter"], ["esc"]]`,
	)
	checkGone(t,
		[2]string{"`API key: x9Qv7Lm2`", "x9Qv7Lm2"},
		[2]string{"API `key: hunter2`", "hunter2"},
		[2]string{"`password := hunter`", "hunter"}, // only a bare key is judged in a span
		[2]string{"`key: x9Qv7Lm2Pq8Rt4Wz`", "x9Qv7Lm2Pq8Rt4Wz"},
		[2]string{`"api_keys": ["hunter2"]`, "hunter2"},
		[2]string{`"keys": ["x9Qv7Lm2Pq8Rt4Wz"]`, "x9Qv7Lm2Pq8Rt4Wz"},
		[2]string{`API "keys": ["hunter2"]`, "hunter2"},
		[2]string{`"keys": [{"token": ["hunter2"]}]`, "hunter2"},
		[2]string{`"passwords": ["enter"]`, "enter"},
	)
}
