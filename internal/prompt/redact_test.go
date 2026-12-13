package prompt

import (
	"strings"
	"testing"
)

func TestRedactPatterns(t *testing.T) {
	const commitSHA = "1234567890abcdef1234567890abcdef12345678"
	tests := []struct {
		name      string
		input     string
		want      string
		wantCount int
	}{
		{"gitlab token prefixes", "glpat-secret glrt-secret gloas-secret gldt-secret glptt-secret", "[MASKED] [MASKED] [MASKED] [MASKED] [MASKED]", 5},
		{"secret assignments", "token=abc private_token=def access_token=ghi password=jkl passwd=mno secret=pqr api_key=stu", "token=[MASKED] private_token=[MASKED] access_token=[MASKED] password=[MASKED] passwd=[MASKED] secret=[MASKED] api_key=[MASKED]", 7},
		{"authorization headers", "Authorization: Bearer abc\nPRIVATE-TOKEN: def", "[MASKED]\n[MASKED]", 2},
		{"private key block", "before -----BEGIN RSA PRIVATE KEY-----\nabc\n-----END RSA PRIVATE KEY----- after", "before [MASKED] after", 1},
		{"url credentials", "https://alice:secret@example.test/path", "https://[MASKED]example.test/path", 1},
		{"long encoded values", strings.Repeat("a", 40) + " commit " + commitSHA, "[MASKED] commit " + commitSHA, 1},
		{"plain URL", "https://example.test/a?b=c", "https://example.test/a?b=c", 0},
		{"SHA in commit position", "commit " + commitSHA + " sha: " + commitSHA, "commit " + commitSHA + " sha: " + commitSHA, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, count := Redact(tt.input)
			if got != tt.want || count != tt.wantCount {
				t.Fatalf("Redact() = (%q, %d), want (%q, %d)", got, count, tt.want, tt.wantCount)
			}
		})
	}
}

func TestRedactSensitiveVariableNames(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"token substring", "CI_JOB_TOKEN=shortsecret", "CI_JOB_TOKEN=[MASKED]"},
		{"password substring", "CI_REGISTRY_PASSWORD=shortsecret", "CI_REGISTRY_PASSWORD=[MASKED]"},
		{"secret substring", "MY_SECRET=shortsecret", "MY_SECRET=[MASKED]"},
		{"key substring", "MONKEY=shortsecret", "MONKEY=[MASKED]"},
		{"passwd substring", "DEPLOY_PASSWD=shortsecret", "DEPLOY_PASSWD=[MASKED]"},
		{"private substring", "GIT_PRIVATE=value", "GIT_PRIVATE=[MASKED]"},
		{"credential substring", "DEPLOY_CREDENTIAL=value", "DEPLOY_CREDENTIAL=[MASKED]"},
		{"auth substring", "REGISTRY_AUTH=value", "REGISTRY_AUTH=[MASKED]"},
		{"colon format", "CI_JOB_TOKEN: a short secret", "CI_JOB_TOKEN: [MASKED] short secret"},
		{"underscore token colon format", "PRIVATE_TOKEN: short", "PRIVATE_TOKEN: [MASKED]"},
		{"quoted colon value", `CI_SECRET: "two words"`, `CI_SECRET: "[MASKED]"`},
		{"export format", "export CI_JOB_TOKEN=x", "export CI_JOB_TOKEN=[MASKED]"},
		{"case insensitive", "prefix_auth=short", "prefix_auth=[MASKED]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, count := Redact(tt.input)
			if got != tt.want || count != 1 {
				t.Fatalf("Redact() = (%q, %d), want (%q, 1)", got, count, tt.want)
			}
		})
	}
}

func TestRedactEveryAssignmentOnLine(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"compound assignments", "PATH=/usr/bin CI_PASSWORD=shortsecret CI_JOB_TOKEN=anothervalue", "PATH=/usr/bin CI_PASSWORD=[MASKED] CI_JOB_TOKEN=[MASKED]"},
		{"equals and quoted values", `PREFIX_TOKEN="two words" and AUTH_COOKIE='session value'`, `PREFIX_TOKEN="[MASKED]" and AUTH_COOKIE='[MASKED]'`},
		{"colon and later assignment", "PREFIX_SECRET: value AUTH_JWT=short", "PREFIX_SECRET: [MASKED] AUTH_JWT=[MASKED]"},
		{"export compound assignment", "export PATH=/bin CI_PASSWORD=short", "export PATH=/bin CI_PASSWORD=[MASKED]"},
		{"long option assignment", "--api-key=short --color=always", "--api-key=[MASKED] --color=always"},
		{"short environment option", "-e CI_JOB_TOKEN=short -e PATH=/bin", "-e CI_JOB_TOKEN=[MASKED] -e PATH=/bin"},
		{"short option assignment", "-eCI_PASSWORD=short -v", "-eCI_PASSWORD=[MASKED] -v"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, _ := Redact(tt.input)
			if got != tt.want {
				t.Fatalf("Redact() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRedactSensitiveKeysAtBoundaries(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"semicolon", "PATH=/usr/bin;CI_PASSWORD=shortsecret", "PATH=/usr/bin;CI_PASSWORD=[MASKED]"},
		{"and operator", "PATH=/bin && CI_TOKEN=short", "PATH=/bin && CI_TOKEN=[MASKED]"},
		{"pipe", "echo ok | CI_SECRET=short", "echo ok | CI_SECRET=[MASKED]"},
		{"comma separated", "mode=fast,api_key=short,enabled=true", "mode=fast,api_key=[MASKED],enabled=true"},
		{"JSON nested keys", `{"token":"x","ok":true,"nested":{"jwt":"y","name":"n"}}`, `{"token":"[MASKED]","ok":true,"nested":{"jwt":"[MASKED]","name":"n"}}`},
		{"YAML quoted key", `"access_token": "two words"`, `"access_token": "[MASKED]"`},
		{"single quoted key", `'private_key': 'two words'`, `'private_key': '[MASKED]'`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, _ := Redact(tt.input)
			if got != tt.want {
				t.Fatalf("Redact() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRedactAdditionalSensitiveVariableNames(t *testing.T) {
	tests := []string{
		"CI_PASS=value",
		"CI_JWT=value",
		"SESSION_COOKIE=value",
		"LOGIN_SESSION=value",
		"TLS_CERT=value",
	}
	for _, input := range tests {
		t.Run(input, func(t *testing.T) {
			got, count := Redact(input)
			if got != strings.SplitN(input, "=", 2)[0]+"=[MASKED]" || count != 1 {
				t.Fatalf("Redact() = (%q, %d), want masked variable and one replacement", got, count)
			}
		})
	}
}

func TestRedactCredentialsInAnyURLScheme(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"http://alice:secret@example.test/path", "http://[MASKED]example.test/path"},
		{"ssh://alice:secret@example.test/repo", "ssh://[MASKED]example.test/repo"},
		{"git://alice:secret@example.test/repo", "git://[MASKED]example.test/repo"},
		{"ftp://alice:secret@example.test/file", "ftp://[MASKED]example.test/file"},
		{"redis://alice:secret@example.test", "redis://[MASKED]example.test"},
		{"postgres://alice:secret@example.test/db", "postgres://[MASKED]example.test/db"},
		{"alice:secret@example.test/repo", "[MASKED]example.test/repo"},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, count := Redact(tt.input)
			if got != tt.want || count != 1 {
				t.Fatalf("Redact() = (%q, %d), want (%q, 1)", got, count, tt.want)
			}
		})
	}
}
