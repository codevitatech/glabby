package environments

import (
	"testing"

	"gitlab.com/codevita-solutions/glabby/internal/ui/uitest/viewtest"
)

func TestPasteIsSafe(t *testing.T) {
	h := newHarness(false)
	h.load()
	d := &viewtest.Driver{View: h.v}
	d.AssertPasteSafe(t, 118, 24, "/")
}
