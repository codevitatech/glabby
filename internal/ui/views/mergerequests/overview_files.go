package mergerequests

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"gitlab.com/codevita-solutions/glabby/internal/model"
	"gitlab.com/codevita-solutions/glabby/internal/textsafe"
	"gitlab.com/codevita-solutions/glabby/internal/ui"
	"gitlab.com/codevita-solutions/glabby/internal/ui/components/listview"
	"gitlab.com/codevita-solutions/glabby/internal/ui/theme"
)

// totals are the file count and line changes of the rule: the detail's, or
// the list's until the detail has arrived.
func (v *Overview) totals() (files, add, del int) {
	if v.haveDetail && v.detail.FileCount > 0 {
		return v.detail.FileCount, v.detail.Additions, v.detail.Deletions
	}
	if v.haveDiffs {
		for _, f := range v.diffs.Files {
			a, d := v.fileCounts(f)
			add, del = add+a, del+d
		}
		return len(v.diffs.Files) + v.diffs.More, add, del
	}
	return v.mr.Files, v.mr.Additions, v.mr.Deletions
}

// fileCounts prefers the GraphQL per-file stats, then the diff's own counts.
func (v *Overview) fileCounts(f model.FileDiff) (add, del int) {
	if s, ok := v.stats[f.NewPath]; ok {
		return s.Additions, s.Deletions
	}
	return f.Additions, f.Deletions
}

// statsByPath indexes the per-file stats; the first entry of a path wins.
func statsByPath(files []model.FileStat) map[string]model.FileStat {
	m := make(map[string]model.FileStat, len(files))
	for _, s := range files {
		if _, ok := m[s.Path]; !ok {
			m[s.Path] = s
		}
	}
	return m
}

func (v *Overview) rule(width int) string {
	files, add, del := v.totals()
	head := fmt.Sprintf("─ changed files (%d) · +%d −%d ", files, add, del)
	return theme.Dim.Render(ansi.Truncate(head+strings.Repeat("─", max(width-ansi.StringWidth(head), 0)), width, ""))
}

func letterStyle(c byte) lipgloss.Style {
	switch c {
	case 'A':
		return theme.OK
	case 'D':
		return theme.StatusStyle(model.StatusFailed)
	case 'R':
		return theme.Info
	}
	return theme.Dim
}

func fileName(f model.FileDiff) string {
	switch {
	case f.OldPath != "" && f.NewPath != "" && f.OldPath != f.NewPath:
		return textsafe.Ident(f.OldPath) + " → " + textsafe.Ident(f.NewPath)
	case f.NewPath != "":
		return textsafe.Ident(f.NewPath)
	}
	return textsafe.Ident(f.OldPath)
}

func (v *Overview) fileRow(f model.FileDiff, selected bool, width int) string {
	bg, marker := listview.RowStyle(selected)
	inner := max(width-listview.MarkerWidth, 0)
	add, del := v.fileCounts(f)
	plainStats := fmt.Sprintf("+%d −%d", add, del)
	statsW := ansi.StringWidth(plainStats)
	leftW := inner - statsW - 1
	letter := f.Status
	if !strings.ContainsRune(statusLetters, rune(letter)) {
		letter = 'M'
	}
	plain := bg(lipgloss.NewStyle())
	if leftW < minFileLeftW {
		leftW, plainStats = inner, ""
	}
	name := ansi.Truncate(fileName(f), max(leftW-3, 0), "…")
	left := plain.Render(" ") + bg(letterStyle(letter)).Render(string(letter)) + plain.Render(" "+name)
	pad := max(leftW-ansi.StringWidth(left), 0)
	out := bg(theme.Accent).Render(marker) + left + plain.Render(strings.Repeat(" ", pad))
	if plainStats != "" {
		out += plain.Render(" ") + bg(theme.OK).Render(fmt.Sprintf("+%d", add)) + plain.Render(" ") + bg(theme.StatusStyle(model.StatusFailed)).Render(fmt.Sprintf("−%d", del))
	}
	return fitStyled(out, width)
}

// fileArea is the rule and what is under it, rows lines tall in total.
func (v *Overview) fileArea(width, rows int) []string {
	if rows <= 0 {
		return nil
	}
	out := []string{v.rule(width)}
	rows--
	switch err := firstErr(v.detailErr, v.diffsErr); {
	case err != nil:
		out = append(out, theme.Warn.Render(cut(ui.ErrText(err), width)))
	case !v.haveDetail || !v.haveDiffs:
		out = append(out, theme.Dim.Render(cut(loadingText, width)))
	default:
		out = append(out, v.fileRows(width, rows)...)
	}
	return out
}

func firstErr(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}

func (v *Overview) fileRows(width, rows int) []string {
	files := v.diffs.Files
	more := v.diffs.More > 0
	if more {
		rows--
	}
	off, end := v.cur.Window(rows, len(files))
	var out []string
	for i := off; i < end; i++ {
		out = append(out, v.fileRow(files[i], i == v.cur.Sel, width))
	}
	if more && rows >= 0 {
		out = append(out, theme.Dim.Render(cut(fmt.Sprintf("  +%d more files · o opens in the browser", v.diffs.More), width)))
	}
	return out
}
