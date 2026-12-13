package schedules

import (
	"testing"

	"gitlab.com/codevita-solutions/glabby/internal/gitlab/gitlabtest"

	"gitlab.com/codevita-solutions/glabby/internal/ui/uitest/viewtest"
)

func TestPasteIsSafe(t *testing.T) {
	d := &viewtest.Driver{View: loaded(newTestView(true, &gitlabtest.Fake{}), nil)}
	d.AssertPasteSafe(t, 118, 24, "/")
}
