package telemetry

import (
	"errors"
	"io/fs"
	"os"
	"regexp"
	"testing"
)

// The release build compiles the receiver in through .goreleaser.yaml; the
// value must pass the same check the sender applies before every send.
func TestReleaseEndpointIsSafe(t *testing.T) {
	data, err := os.ReadFile("../../.goreleaser.yaml")
	if errors.Is(err, fs.ErrNotExist) {
		t.Skip(".goreleaser.yaml is not part of this source tree (public source)")
	}
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`internal/telemetry\.Endpoint=(\S+)`).FindSubmatch(data)
	if m == nil {
		t.Fatal(".goreleaser.yaml sets no telemetry.Endpoint")
	}
	if got := string(m[1]); got != "https://glabby-insights.codevita.solutions" || !safeEndpoint(got) {
		t.Fatalf("release endpoint %q is not the expected https receiver", got)
	}
}
