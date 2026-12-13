package auth

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"gitlab.com/codevita-solutions/glabby/internal/config"
)

// FuzzGlabHostMatching ensures a glab token is returned only for the host
// bound to its YAML entry, with the same host normalization as contexts.
func FuzzGlabHostMatching(f *testing.F) {
	f.Add("https://GitLab.com/", "gitlab.com")
	f.Add("gitlab.com", "HTTPS://GITLAB.COM/")
	f.Add("gitlab.com", "other.example")
	f.Add("", "")
	f.Add("https://gitlab.Kiosk.test", "gitlab.kiosk.test")

	path := filepath.Join(f.TempDir(), "config.yml")
	f.Fuzz(func(t *testing.T, contextHost, yamlHost string) {
		if len(contextHost)+len(yamlHost) > 64<<10 {
			t.Skip()
		}
		yamlHost = strings.ToValidUTF8(yamlHost, "\uFFFD")
		const token = "fuzz-test-token"
		data, err := yaml.Marshal(struct {
			Hosts map[string]struct {
				Token string `yaml:"token"`
			} `yaml:"hosts"`
		}{Hosts: map[string]struct {
			Token string `yaml:"token"`
		}{yamlHost: {Token: token}}})
		if err != nil {
			t.Fatal("marshal glab config fixture")
		}
		if !yamlKeyRoundTrips(data, yamlHost, token) {
			t.Skip()
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal("write glab config fixture")
		}

		got := (Resolver{GlabConfigPath: path}).glabToken(contextHost, func(string) string { return "" })
		want := ""
		if productHostsMatch(contextHost, yamlHost) {
			want = token
		}
		// Independent check: for plain ASCII hosts the binding is the
		// scheme-stripped, ASCII-lower-cased, slash-trimmed text.
		if plainHostsMatch(contextHost, yamlHost) && got != token {
			t.Fatal("glab token missing for hosts that are equal after plain normalization")
		}
		if got != want {
			t.Fatal("glab token host matching disagrees with normalized host binding")
		}
	})
}

// plainHost is a test-local host normalization: scheme stripped, ASCII
// lower-cased, trailing "/" removed. It returns "" for anything that is not a
// simple name (path, port, userinfo, odd bytes), which the product may handle
// differently, so only the agreeing case is compared.
func plainHost(h string) string {
	if scheme, after, ok := strings.Cut(h, "://"); ok {
		if scheme == "" || strings.Trim(scheme, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ") != "" {
			return ""
		}
		h = after
	}
	h = strings.TrimSuffix(h, "/")
	for i := range len(h) {
		c := h[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '.', c == '-':
		default:
			return ""
		}
	}
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, h)
}

// yamlKeyRoundTrips reports whether yaml.v3 can read back the fixture it
// wrote. It can emit a key (e.g. one starting with a tab) it cannot parse;
// such a fixture says nothing about host matching.
func yamlKeyRoundTrips(data []byte, key, token string) bool {
	var back map[string]map[string]map[string]string
	return yaml.Unmarshal(data, &back) == nil && back["hosts"][key]["token"] == token
}

func plainHostsMatch(a, b string) bool {
	h := plainHost(a)
	return h != "" && h == plainHost(b)
}

func productHostsMatch(a, b string) bool {
	n := config.NormalizeHost(a)
	return n != "" && n == config.NormalizeHost(b)
}
