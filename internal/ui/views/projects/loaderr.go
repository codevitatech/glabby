package projects

import (
	tea "github.com/charmbracelet/bubbletea"

	"gitlab.com/codevita-solutions/glabby/internal/ui"
)

func (v *View) clearPending() {
	lv := v.lvl()
	lv.gPending, lv.pPending = false, false
}

func (v *View) levelBusy() bool {
	lv := v.lvl()
	if lv.gBusy || lv.pBusy {
		return true
	}
	return len(v.path) == 0 && (v.meBusy || v.recentBusy)
}

// levelToast reports an un-shown load failure of the open level once at least
// one row is present; an empty level shows the error in emptyText instead.
func (v *View) levelToast() tea.Cmd {
	lv := v.lvl()
	if len(v.levelRows()) == 0 {
		if !v.levelBusy() {
			lv.gPending, lv.pPending = false, false
		}
		return nil
	}
	var cmds []tea.Cmd
	if lv.gPending && lv.gErr != nil {
		lv.gPending = false
		cmds = append(cmds, ui.Toast("could not load groups: "+ui.ErrText(lv.gErr)))
	}
	if lv.pPending && lv.pErr != nil {
		lv.pPending = false
		cmds = append(cmds, ui.Toast("could not load projects: "+ui.ErrText(lv.pErr)))
	}
	return tea.Batch(cmds...)
}
