package runners

import (
	"testing"

	"gitlab.com/codevita-solutions/glabby/internal/ui/uitest"
)

func TestQARunnersFitEverySize(t *testing.T) {
	v := loaded(newTestView(), fixtures())
	uitest.CheckScreen(t, func(w, h int) string { return v.View(w, h) })
}
