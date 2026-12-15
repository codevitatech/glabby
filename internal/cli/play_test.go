package cli

import (
	"testing"

	"gitlab.com/codevita-solutions/glabby/internal/ui"
)

func TestWirePlay(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	var off ui.Deps
	wirePlay(&off, nil)
	if off.NewPlay != nil || off.Best != nil {
		t.Fatal("play wired with the experiment off")
	}
	var on ui.Deps
	wirePlay(&on, map[string]bool{"play": true})
	if on.NewPlay == nil || on.Best == nil {
		t.Fatalf("play not wired: %+v", on)
	}
}
