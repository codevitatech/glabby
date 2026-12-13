package mergerequests

import (
	"testing"

	"gitlab.com/codevita-solutions/glabby/internal/gitlab/gitlabtest"
	"gitlab.com/codevita-solutions/glabby/internal/ui/uitest"
)

func TestQAMergeRequestsFitEverySize(t *testing.T) {
	v := loaded(newTestView(&gitlabtest.Fake{}, true), fixtures())
	uitest.CheckScreen(t, func(w, h int) string { return v.View(w, h) })
}
