package jobs

import (
	"testing"

	"gitlab.com/codevita-solutions/glabby/internal/gitlab/gitlabtest"
	"gitlab.com/codevita-solutions/glabby/internal/ui/uitest"
)

// QA (after the shared-helper refactor): every tab fits every size.
func TestQAJobsFitEverySizeEveryTab(t *testing.T) {
	for _, tab := range []string{"1", "2", "3", "4", "5"} {
		v := loaded(newTestView(&gitlabtest.Fake{}, true), fixtures())
		v = key(v, tab)
		uitest.CheckScreen(t, func(w, h int) string { return v.View(w, h) })
	}
}
