package schedules

import (
	"testing"

	"gitlab.com/codevita-solutions/glabby/internal/gitlab/gitlabtest"
	"gitlab.com/codevita-solutions/glabby/internal/ui/uitest"
)

func TestQASchedulesFitEverySize(t *testing.T) {
	v := loaded(newTestView(true, &gitlabtest.Fake{}), fixtures())
	uitest.CheckScreen(t, func(w, h int) string { return v.View(w, h) })
}
