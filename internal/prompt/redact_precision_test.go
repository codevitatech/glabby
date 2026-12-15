package prompt

import (
	"strings"
	"testing"
	"time"
)

const (
	rndB64  = "q8Zt3VnR0xLw9KfYb2HcJmP7sUa5DgEoXi1TeN4rBkQ6yWzC"
	rndHex  = "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"
	fakeJWT = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U"
	// Fake secrets are joined at run time so secret scanners do not match the source.
	fakeTail = "abcdefghij1234567890"
	fakeGLPA = "glpat-" + "xxxxxxxxxxxxxxxxxxxx"
)

// secretCases must stay masked: the secret must not survive Redact.
var secretCases = []struct{ name, input, secret string }{
	{"glpat", "token " + fakeGLPA, fakeGLPA},
	{"gldt", "x gldt-" + fakeTail, "gldt-" + fakeTail},
	{"glrt", "x glrt-" + fakeTail, "glrt-" + fakeTail},
	{"gloas", "x gloas-" + fakeTail, "gloas-" + fakeTail},
	{"glptt", "x glptt-" + fakeTail, "glptt-" + fakeTail},
	{"aws key", "AWS_ACCESS_KEY_ID=" + "AKIA" + "IOSFODNN7EXAMPLE" + " AWS_SECRET_ACCESS_KEY=wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY", "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"},
	{"jwt", "got " + fakeJWT, fakeJWT},
	{"pem", "-----BEGIN RSA PRIVATE" + " KEY-----\nMIIEowIBAAKCAQEA\n-----END RSA PRIVATE" + " KEY-----", "MIIEowIBAAKCAQEA"},
	{"url userinfo", "git clone https://bob:hunter2@example.test/x.git", "hunter2"},
	{"authorization", "Authorization: Bearer abc123def", "abc123def"},
	{"bearer header", "authorization: Bearer zzz999", "zzz999"},
	{"password env", "PASSWORD=hunter2", "hunter2"},
	{"export", "export API_TOKEN=abc123", "abc123"},
	{"diff plus", "+DB_PASSWORD=sup3rsecret", "sup3rsecret"},
	{"yaml quoted", `token: "s3cr3t"`, "s3cr3t"},
	{"json", `{"api_key": "x9Qv7"}`, "x9Qv7"},
	{"secret key quoted", "SECRET_KEY = 'abc'", "abc"},
	{"yaml password", "password: hunter2", "hunter2"},
	{"go literal", `password := "hunter2"`, "hunter2"},
	{"go const", `apiKey = "k3yv4lue"`, "k3yv4lue"},
	{"b64 alone", rndB64, rndB64},
	{"b64 after equals", "data=" + rndB64, rndB64},
	{"hex alone", rndHex, rndHex},
	{"padded b64", "blob " + rndB64[:44] + "==", rndB64[:44]},
	{"secret as path tail", "a/b/" + rndB64, rndB64},
	{"secret as path tail with slashes", "a/b/c/" + rndB64, rndB64},
	{"hex tail on path", "src/lib/" + rndHex, rndHex},
	{"padded path", "a/b/c/" + strings.Repeat("abc", 5) + "==" + strings.Repeat("x", 30), strings.Repeat("x", 30)},
	{"diff header", "diff --git a/x b/x " + rndB64, rndB64},
	{"minus header", "--- a/x " + rndB64, rndB64},
	{"plus header", "+++ b/x " + rndB64, rndB64},
	{"walrus glpat", `x := "` + fakeGLPA + `"`, fakeGLPA},
	{"walrus jwt", `session := "` + fakeJWT + `"`, fakeJWT},
	{"plain word before paren", "PASSWORD=hunter2(x)", "hunter2"},
	{"camel key", `apiKey: "abc"`, "abc"},
	{"concatenated", "GITLABTOKEN=abc123", "abc123"},
	{"session id", "SESSIONID=abc123", "abc123"},
	{"plural", "api_keys: abc123", "abc123"},
	{"name API_KEY2=abc123def", "API_KEY2=abc123def", "abc123def"},
	{"name DB_PASS2=x", "DB_PASS2=x", "x"},
	{"name KEY1=x", "KEY1=x", "x"},
	{"name CERT2=x", "CERT2=x", "x"},
	{"name AUTH0=x", "AUTH0=x", "x"},
	{"name JWT1=abc", "JWT1=abc", "abc"},
	{"name COOKIE2=abc", "COOKIE2=abc", "abc"},
	{"name apiKey2=abc", "apiKey2=abc", "abc"},
	{"name export SSHPASS=hunter2pass", "export SSHPASS=hunter2pass", "hunter2pass"},
	{"name DBPASS=hunter2", "DBPASS=hunter2", "hunter2"},
	{"name MYSQLPASS=hunter2", "MYSQLPASS=hunter2", "hunter2"},
	{"name REDISPASS=hunter2", "REDISPASS=hunter2", "hunter2"},
	{"name KEYSTOREPASS=hunter2", "KEYSTOREPASS=hunter2", "hunter2"},
	{"name SSHKEY=hunter2", "SSHKEY=hunter2", "hunter2"},
	{"name GPGKEY=hunter2", "GPGKEY=hunter2", "hunter2"},
	{"name DEPLOYKEY=hunter2", "DEPLOYKEY=hunter2", "hunter2"},
	{"name PRIVKEY=hunter2", "PRIVKEY=hunter2", "hunter2"},
	{"name MASTERKEY=hunter2", "MASTERKEY=hunter2", "hunter2"},
	{"name ENCRYPTIONKEY=hunter2", "ENCRYPTIONKEY=hunter2", "hunter2"},
	{"name SIGNINGKEY=hunter2", "SIGNINGKEY=hunter2", "hunter2"},
	{"name LICENSEKEY=hunter2", "LICENSEKEY=hunter2", "hunter2"},
	{"name HMACKEY=hunter2", "HMACKEY=hunter2", "hunter2"},
	{"name NPMAUTH=hunter2", "NPMAUTH=hunter2", "hunter2"},
	{"name SESSIONKEY=hunter2", "SESSIONKEY=hunter2", "hunter2"},
	{"name PASSCODE=123456", "PASSCODE=123456", "123456"},
	{"hex hook path", "https://api.netlify.com/build_hooks/5c23354f454e1350f8543e78", "5c23354f454e1350f8543e78"},
	{"hex path segments", "9f86d081884c7d659a2feaa0/c55ad015a3bf4f1b2b0b822c/d15d6c15b0f00a08", "c55ad015a3bf4f1b2b0b822c"},
	{"call with capital", "password=SuperSecret(prod)", "SuperSecret"},
	{"call with dotted digits", "PASSWORD=Summer.2024(x)", "Summer.2024"},
	{"call with underscore digit", "PASSWORD=my_pass(1)", "my_pass"},
	{"makefile walrus", "API_TOKEN := abc123secretvalue", "abc123secretvalue"},
	{"makefile walrus password", "DB_PASSWORD := s3cr3tPass", "s3cr3tPass"},
	{"go raw string", "token := `abc123def`", "abc123def"},
	{"equals raw string", "token = `abc123def`", "abc123def"},
}

func TestRedactKeepsSecretsMasked(t *testing.T) {
	for _, tt := range secretCases {
		t.Run(tt.name, func(t *testing.T) {
			got, count := Redact(tt.input)
			if strings.Contains(got, tt.secret) || count == 0 {
				t.Fatalf("Redact(%q) = (%q, %d); secret %q survived", tt.input, got, count, tt.secret)
			}
		})
	}
}

func TestRedactLeavesCodeAlone(t *testing.T) {
	tests := []struct{ name, input string }{
		{"import path", "\t\"gitlab.com/codevita-solutions/glabby/internal/ui/components/promptmodal\""},
		{"module path", "module gitlab.com/codevita-solutions/glabby/internal/ui/components/promptmodal"},
		{"diff header", "diff --git a/internal/ui/components/promptmodal/promptmodal.go b/internal/ui/components/promptmodal/promptmodal.go"},
		{"diff headers long", "--- a/internal/ui/components/promptmodal/promptmodal_test_helpers\n+++ b/internal/ui/components/promptmodal/promptmodal_test_helpers"},
		{"separator rule", strings.Repeat("-", 60) + "\n" + strings.Repeat("=", 60)},
		{"walrus call", "session := helperSession(ctx)"},
		{"equality", "if token == nil {"},
		{"equality literal", `if token == "x" {`},
		{"map key bool", `"k.KEY": true,`},
		{"field call", `Token: os.Getenv("GITLAB_TOKEN"),`},
		{"comment", "// the auth header is set below"},
		{"keyring", "keyring: file"},
		{"monkey", "monkey = banana"},
		{"authorship", "authorship: team"},
		{"camel call", "token = getToken(ctx)"},
		{"nil", "password: nil"},
		{"getpass", "password = getpass.getpass(prompt)"},
		{"field access", "token := cfg.Token"},
		{"x86 triple", "/usr/lib/x86_64-linux-gnu/some/path/to/promptmodal_test_helpers/more"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, count := Redact(tt.input)
			if got != tt.input || count != 0 {
				t.Fatalf("Redact(%q) = (%q, %d), want unchanged", tt.input, got, count)
			}
		})
	}
}

func TestIsSensitiveVariableWords(t *testing.T) {
	for _, name := range []string{"API_KEY", "apiKey", "k.KEY", "AWSKey", "api-key", "keys", "CI_JOB_TOKEN", "GitlabToken", "x_AUTH_y", "API_KEY2", "AUTH0", "SSHPASS", "PASSCODE", "SESSIONKEY", "apiKey2", "NPMAUTH"} {
		if !isSensitiveVariable(name) {
			t.Errorf("%q should be sensitive", name)
		}
	}
	for _, name := range []string{"keyring", "monkey", "authorship", "helperSession2x", "certain", "passage", "privately", "compass", "bypass", "turkey", "concert", "obsession"} {
		if isSensitiveVariable(name) {
			t.Errorf("%q should not be sensitive", name)
		}
	}
}

func TestRedactLargeInputCompletes(t *testing.T) {
	big := strings.Repeat("a/b/c/dd "+strings.Repeat("session := helperSession(x)  ", 3)+"-----\n", 20000)
	got, _ := Redact(big)
	if got != big {
		t.Fatalf("large clean input changed")
	}
	runs := strings.Repeat("a/"+strings.Repeat("b", 30)+"/", 20000)
	for _, tail := range []string{"", ")"} {
		line := strings.Repeat("token=getToken( ", 20000) + tail
		start := time.Now()
		if _, count := Redact(line); count == 0 {
			t.Fatalf("unclosed calls were not masked")
		}
		if d := time.Since(start); d > 5*time.Second {
			t.Fatalf("long call line took %v", d)
		}
	}
	out, count := Redact(runs)
	if count == 0 || strings.Contains(out, strings.Repeat("b", 30)) {
		t.Fatalf("long b-segment runs not masked: count %d", count)
	}
}

func BenchmarkRedactCode(b *testing.B) {
	in := strings.Repeat("session := helperSession(ctx)\nimport \"gitlab.com/codevita-solutions/glabby/internal/ui\"\ntoken == nil\n", 2000)
	b.SetBytes(int64(len(in)))
	for b.Loop() {
		Redact(in)
	}
}

func FuzzRedactKeepsSecrets(f *testing.F) {
	secrets := []string{fakeGLPA, fakeJWT, rndB64, rndHex, "9f86d081884c7d659a2feaa0/c55ad015a3bf4f1b2b0b822c/d15d6c15b0f00a08"}
	f.Add("a\nb", uint8(0), uint8(1))
	f.Add("diff --git a/x b/x\nsession := f(x)\n", uint8(5), uint8(2))
	f.Add("token == nil // auth", uint8(3), uint8(0))
	f.Fuzz(func(t *testing.T, noise string, pos, which uint8) {
		secret := secrets[int(which)%len(secrets)]
		cut := 0
		if len(noise) > 0 {
			cut = int(pos) % (len(noise) + 1)
		}
		// The secret sits between whole noise runs, not inside a token it
		// would merge with, so cut at a rune boundary and add a space gap.
		for cut > 0 && cut < len(noise) && noise[cut]&0xC0 == 0x80 {
			cut--
		}
		in := noise[:cut] + " " + secret + " " + noise[cut:]
		out, _ := Redact(in)
		if strings.Contains(out, secret) {
			t.Fatalf("secret survived in %q -> %q", in, out)
		}
		// Secrets after an assignment must be masked too.
		in = noise[:cut] + "\nPASSWORD=hunter2xyz\n" + noise[cut:]
		out, _ = Redact(in)
		if strings.Contains(out, "hunter2xyz") && !strings.Contains(noise, "\"") && !strings.Contains(noise, "'") {
			t.Fatalf("password survived in %q -> %q", in, out)
		}
	})
}

func FuzzRedactCIVariables(f *testing.F) {
	names := []string{"SSHPASS", "DEPLOYKEY", "API_KEY2", "PGPASSWORD", "NODE_AUTH_TOKEN", "DB_PASS2", "AUTH0", "JWT1", "apiKey2", "PASSCODE", "SESSIONKEY", "NPMAUTH", "CI_JOB_TOKEN", "AWS_SECRET_ACCESS_KEY", "KEYSTOREPASS", "TLS_CERT"}
	for i := range names {
		f.Add(uint8(i), "x7Kq9", uint8(0))
	}
	f.Fuzz(func(t *testing.T, which uint8, value string, form uint8) {
		value, ok := plainSecretValue(value)
		if !ok {
			return
		}
		name := names[int(which)%len(names)]
		var in string
		switch form % 4 {
		case 0:
			in = name + "=" + value
		case 1:
			in = "export " + name + "=" + value
		case 2:
			in = name + ": " + value
		default:
			in = "+" + name + "=" + value
		}
		if out, _ := Redact(in); strings.Contains(out, value) {
			t.Fatalf("value survived: %q -> %q", in, out)
		}
	})
}

// plainSecretValue keeps letter-only fuzz values (quoting and code shapes have
// their own tests) and makes sure they are not one of the exempt constants.
func plainSecretValue(value string) (string, bool) {
	if value == "" {
		return "", false
	}
	for i := range len(value) {
		if c := value[i]; c < 'A' || c > 'z' || c > 'Z' && c < 'a' {
			return "", false
		}
	}
	return "Z" + value + "9", true
}
