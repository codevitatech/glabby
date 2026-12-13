package ratelimit

import (
	"net/url"
	"strings"
	"testing"
)

// FuzzRedirectOrigin checks that hostile redirect locations cannot compare
// equal to a different or unusable origin.
func FuzzRedirectOrigin(f *testing.F) {
	for _, seed := range []string{
		"https://gitlab.example.com/x",
		"https://GITLAB.EXAMPLE.COM:443/x",
		"http://gitlab.example.com/x",
		"https://gitlab.example.com.evil.test/x",
		"https://gitlab.Kxample.com/x",
		"//other.example/path",
		"//:",
		"https://gitlab.example.com:bad/x",
		"https://user:pass@other.example/path?sig=secret",
		"https://gitlab.example.com/\x1b]52;c;x\a",
	} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, location string) {
		if len(location) > 64<<10 {
			t.Skip()
		}
		gotURL, err := url.Parse(location)
		if err != nil {
			return
		}
		base, _ := url.Parse("https://gitlab.example.com")
		wantKey := referenceOriginKey(gotURL)
		if got := OriginKey(gotURL); got != wantKey {
			t.Fatal("OriginKey differs from the fail-closed origin oracle")
		}
		wantSame := wantKey != "" && wantKey == referenceOriginKey(base)
		got := SameOrigin(base, gotURL)
		if got != wantSame {
			t.Fatal("SameOrigin accepted an unexpected redirect origin")
		}
		if got && !sameHostAndPort(base, gotURL) {
			t.Fatal("SameOrigin accepted a different host or effective port")
		}
	})
}

func referenceOriginKey(u *url.URL) string {
	host := u.Host
	if host == "" {
		return ""
	}
	for i := range len(host) {
		if host[i] >= 0x80 {
			return ""
		}
	}
	host = strings.ToLower(host)
	host = strings.TrimSuffix(host, ":")
	switch strings.ToLower(u.Scheme) {
	case "http":
		host = strings.TrimSuffix(host, ":80")
	case "https":
		host = strings.TrimSuffix(host, ":443")
	}
	if host == "" {
		return ""
	}
	return strings.ToLower(u.Scheme) + "://" + host
}

// sameHostAndPort is an independent property for SameOrigin: equal schemes,
// ASCII-lower-cased hosts and effective ports (explicit, else the scheme's
// default). It uses url.URL's own host and port split, not the key algorithm.
func sameHostAndPort(a, b *url.URL) bool {
	if !strings.EqualFold(a.Scheme, b.Scheme) {
		return false
	}
	if !strings.EqualFold(a.Hostname(), b.Hostname()) {
		return false
	}
	return effectivePort(a) == effectivePort(b)
}

func effectivePort(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		return "443"
	case "http":
		return "80"
	}
	return ""
}
