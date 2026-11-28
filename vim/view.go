package vim

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
)

var (
	cursorStyle    = lipgloss.NewStyle().Reverse(true)
	selectionStyle = lipgloss.NewStyle().Background(lipgloss.AdaptiveColor{Light: "#cfd8dc", Dark: "#444c56"})
	headingStyle   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#8839ef", Dark: "#c6a0f6"})
	frontStyle     = lipgloss.NewStyle().Faint(true)
	modeStyle      = lipgloss.NewStyle().Bold(true).Reverse(true).Padding(0, 1)
	statusStyle    = lipgloss.NewStyle().Faint(true)
)

type vrow struct{ line, start, end int }

func runeWidth(r rune) int {
	if r == '\t' {
		return 1
	}
	return runewidth.RuneWidth(r)
}

// wrap splits a line into display rows of at most width cells, breaking after spaces.
func wrap(line []rune, width int) [][2]int {
	width = max(width, 1)
	var segs [][2]int
	start, w, lastSpace := 0, 0, -1
	for i, r := range line {
		rw := runeWidth(r)
		if w+rw > width {
			cut := i
			if lastSpace >= start {
				cut = lastSpace + 1
			}
			segs = append(segs, [2]int{start, cut})
			start, w, lastSpace = cut, 0, -1
			for j := start; j < i; j++ {
				w += runeWidth(line[j])
				if line[j] == ' ' {
					lastSpace = j
				}
			}
		}
		if r == ' ' {
			lastSpace = i
		}
		w += rw
	}
	return append(segs, [2]int{start, len(line)})
}

func (e *Editor) layout() (rows []vrow, cursorRow int) {
	e.frontEnd = -1
	if len(e.lines) > 0 && string(e.lines[0]) == "---" {
		for i := 1; i < len(e.lines); i++ {
			if string(e.lines[i]) == "---" {
				e.frontEnd = i
				break
			}
		}
	}
	for i, l := range e.lines {
		segs := wrap(l, e.width-1)
		for si, s := range segs {
			if i == e.row && e.col >= s[0] && (e.col < s[1] || si == len(segs)-1) {
				cursorRow = len(rows)
			}
			rows = append(rows, vrow{i, s[0], s[1]})
		}
	}
	return rows, cursorRow
}

func (e *Editor) baseStyle(line int) lipgloss.Style {
	switch {
	case line <= e.frontEnd:
		return frontStyle
	case strings.HasPrefix(string(e.lines[line]), "#"):
		return headingStyle
	}
	return lipgloss.NewStyle()
}

// View renders height rows: height-1 of text and one status row.
func (e *Editor) View() string {
	textRows := max(e.height-1, 1)
	rows, cursorRow := e.layout()
	if cursorRow < e.top {
		e.top = cursorRow
	}
	if cursorRow >= e.top+textRows {
		e.top = cursorRow - textRows + 1
	}
	selA, selB, selecting := e.selection()

	var out []string
	for i := e.top; i < min(e.top+textRows, len(rows)); i++ {
		vr := rows[i]
		base := e.baseStyle(vr.line)
		line := e.lines[vr.line]
		var sb strings.Builder
		var run strings.Builder
		var runStyle lipgloss.Style
		flush := func() {
			if run.Len() > 0 {
				sb.WriteString(runStyle.Render(run.String()))
				run.Reset()
			}
		}
		put := func(text string, st lipgloss.Style) {
			if run.Len() > 0 && st.String() != runStyle.String() {
				flush()
			}
			runStyle = st
			run.WriteString(text)
		}
		for c := vr.start; c < vr.end; c++ {
			st := base
			text := string(line[c])
			if line[c] == '\t' {
				text = " "
			}
			switch {
			case i == cursorRow && c == e.col && e.mode != Command:
				st = cursorStyle
			case selecting && inSelection(vr.line, c, selA, selB, e.mode == VisualLine):
				st = selectionStyle
			}
			put(text, st)
		}
		if i == cursorRow && e.col >= len(line) && e.mode != Command {
			put(" ", cursorStyle)
		}
		flush()
		out = append(out, sb.String())
	}
	for len(out) < textRows {
		out = append(out, "")
	}
	return strings.Join(append(out, e.statusRow()), "\n")
}

func inSelection(row, col int, a, b pos, lines bool) bool {
	if row < a.row || row > b.row {
		return false
	}
	if lines {
		return true
	}
	if row == a.row && col < a.col {
		return false
	}
	return !(row == b.row && col > b.col)
}

func (e *Editor) statusRow() string {
	if e.mode == Command {
		return ":" + string(e.cmd) + cursorStyle.Render(" ")
	}
	left := modeStyle.Render(e.mode.String())
	info := e.msg
	if p := e.Pending(); p != "" {
		info = p
	}
	right := strconv.Itoa(e.row+1) + ":" + strconv.Itoa(e.col+1)
	gap := max(e.width-lipgloss.Width(left)-lipgloss.Width(info)-len(right)-2, 1)
	return left + " " + statusStyle.Render(info+strings.Repeat(" ", gap)+right)
}
