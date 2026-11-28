package vim

import (
	"slices"
	"strconv"
	"strings"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
)

const (
	exclusive = iota
	inclusive
	linewise
)

var namedKeys = map[string]string{
	"left": "h", "right": "l", "up": "k", "down": "j",
	"home": "0", "end": "$", " ": "l", "backspace": "h", "delete": "x",
}

func (e *Editor) normalKey(k tea.KeyMsg) {
	if k.Paste || k.Alt {
		return
	}
	s := k.String()
	if alias, ok := namedKeys[s]; ok {
		s = alias
	}
	switch s {
	case "esc":
		if e.mode == Visual || e.mode == VisualLine {
			e.mode = Normal
			e.settle()
		}
		e.keys, e.count = "", ""
		return
	case "ctrl+d":
		e.keys, e.count = "", ""
		e.moveVert(e.row + max(e.height/2, 1))
		return
	case "ctrl+u":
		e.keys, e.count = "", ""
		e.moveVert(e.row - max(e.height/2, 1))
		return
	case "ctrl+r":
		e.redoStep()
		return
	}
	if len([]rune(s)) != 1 {
		return
	}

	if (s >= "1" && s <= "9") || (s == "0" && e.count != "") {
		e.count += s
		return
	}
	seq := e.keys + s
	hasCount := e.count != ""
	n := 1
	if hasCount {
		n, _ = strconv.Atoi(e.count)
	}
	keep := false
	defer func() {
		if keep {
			e.keys = seq
		} else {
			e.keys, e.count = "", ""
		}
	}()

	switch seq {
	case "g", "d", "c", "y", "dg", "cg", "yg", "di", "da", "ci", "ca", "yi", "ya", "r":
		if e.mode == Normal || seq == "g" || seq == "r" {
			keep = true
			return
		}
	}
	if len(seq) == 2 && seq[0] == 'r' {
		e.replaceChar(rune(seq[1]), n)
		return
	}

	if e.mode == Normal && len(seq) >= 2 && strings.ContainsRune("dcy", rune(seq[0])) {
		e.operatorKey(seq, n, hasCount)
		return
	}

	// plain motions
	if e.runMotion(seq, n, hasCount) {
		return
	}

	if e.mode != Normal {
		e.visualKey(s)
		return
	}
	e.normalCommand(s, n)
}

func (e *Editor) runMotion(key string, n int, hasCount bool) bool {
	dest, _, ok := e.motion(key, n, hasCount, false)
	if !ok && !isMotion(key) {
		return false
	}
	if !ok {
		return true
	}
	switch key {
	case "j", "k":
		e.moveVert(dest.row)
	case "G", "gg":
		e.setCursor(pos{dest.row, e.firstNonBlank(dest.row)})
	default:
		e.setCursor(dest)
	}
	return true
}

func isMotion(key string) bool {
	return strings.Contains(" h l j k w b e 0 ^ $ G gg { } ", " "+key+" ")
}

func (e *Editor) operatorKey(seq string, n int, hasCount bool) {
	op := string(seq[0])
	rest := seq[1:]
	cur := pos{e.row, e.col}
	switch {
	case rest == op:
		e.operate(op, cur, pos{min(e.row+n-1, len(e.lines)-1), 0}, linewise)
	case len(rest) == 2 && (rest[0] == 'i' || rest[0] == 'a'):
		if rest[1] != 'w' {
			return
		}
		if a, b, ok := e.wordObject(rest[0] == 'i'); ok {
			e.operate(op, a, b, exclusive)
		}
	default:
		if op == "c" && rest == "w" && e.col < len(e.lines[e.row]) && classOf(e.lines[e.row][e.col]) != 0 {
			rest = "e"
		}
		dest, kind, ok := e.motion(rest, n, hasCount, true)
		if !ok {
			return
		}
		e.operate(op, cur, dest, kind)
	}
}

// operate applies op ("d", "c", "y") over the range a..b.
func (e *Editor) operate(op string, a, b pos, kind int) {
	if b.row < a.row || (b.row == a.row && b.col < a.col) {
		a, b = b, a
	}
	if kind == linewise {
		e.operateLines(op, a.row, b.row)
		return
	}
	if kind == inclusive {
		b.col++
	}
	b.col = min(b.col, len(e.lines[b.row]))
	text := e.textRange(a, b)
	e.reg, e.regLine = text, false
	switch op {
	case "y":
		e.setCursor(a)
	case "d", "c":
		e.touch()
		e.deleteRange(a, b)
		if op == "c" {
			e.mode = Insert
		}
		e.setCursor(a)
	}
}

func (e *Editor) operateLines(op string, r1, r2 int) {
	var sb strings.Builder
	for r := r1; r <= r2; r++ {
		if r > r1 {
			sb.WriteByte('\n')
		}
		sb.WriteString(string(e.lines[r]))
	}
	e.reg, e.regLine = sb.String(), true
	switch op {
	case "y":
		e.row = r1
		e.settle()
		if r2 > r1 {
			e.msg = strconv.Itoa(r2-r1+1) + " lines yanked"
		}
	case "d":
		e.touch()
		e.lines = slices.Delete(e.lines, r1, r2+1)
		if len(e.lines) == 0 {
			e.lines = [][]rune{nil}
		}
		e.row = min(r1, len(e.lines)-1)
		e.setCursor(pos{e.row, e.firstNonBlank(e.row)})
	case "c":
		e.touch()
		e.lines = slices.Replace(e.lines, r1, r2+1, nil)
		e.row = r1
		e.mode = Insert
		e.setCursor(pos{r1, 0})
	}
}

func (e *Editor) replaceChar(r rune, n int) {
	line := e.lines[e.row]
	if e.col+n > len(line) {
		return
	}
	e.touch()
	for i := range n {
		line[e.col+i] = r
	}
	e.setCursor(pos{e.row, e.col + n - 1})
}

func (e *Editor) normalCommand(s string, n int) {
	cur := pos{e.row, e.col}
	line := e.lines[e.row]
	switch s {
	case "i":
		e.mode = Insert
	case "a":
		e.mode = Insert
		if len(line) > 0 {
			e.col++
		}
	case "I":
		e.mode = Insert
		e.col = e.firstNonBlank(e.row)
		if len(line) == 0 {
			e.col = 0
		}
	case "A":
		e.mode = Insert
		e.col = len(line)
	case "o", "O":
		e.touch()
		at := e.row
		if s == "o" {
			at++
		}
		e.lines = slices.Insert(e.lines, at, nil)
		e.row, e.col, e.mode = at, 0, Insert
	case "x":
		e.operate("d", cur, pos{e.row, e.col + n}, exclusive)
	case "X":
		e.operate("d", pos{e.row, max(e.col-n, 0)}, cur, exclusive)
	case "D":
		e.operate("d", cur, pos{e.row, len(line)}, exclusive)
	case "C":
		e.operate("c", cur, pos{e.row, len(line)}, exclusive)
	case "s":
		e.operate("c", cur, pos{e.row, e.col + n}, exclusive)
	case "S":
		e.operateLines("c", e.row, min(e.row+n-1, len(e.lines)-1))
	case "Y":
		e.operateLines("y", e.row, min(e.row+n-1, len(e.lines)-1))
	case "p":
		e.paste(true, n)
	case "P":
		e.paste(false, n)
	case "u":
		e.undoStep()
	case "J":
		e.join(n)
	case "v":
		e.mode, e.anchor = Visual, cur
	case "V":
		e.mode, e.anchor = VisualLine, cur
	case ":":
		e.mode, e.cmd = Command, nil
	default:
		return
	}
	e.want = e.col
	if e.mode != Insert {
		e.settle()
	}
}

func (e *Editor) join(n int) {
	if e.row >= len(e.lines)-1 {
		return
	}
	e.touch()
	for range max(n-1, 1) {
		if e.row >= len(e.lines)-1 {
			break
		}
		next := strings.TrimLeft(string(e.lines[e.row+1]), " \t")
		cur := string(e.lines[e.row])
		sep := " "
		if cur == "" || next == "" {
			sep = ""
		}
		at := len([]rune(cur))
		e.lines[e.row] = []rune(cur + sep + next)
		e.lines = slices.Delete(e.lines, e.row+1, e.row+2)
		e.col = at
	}
	e.settle()
}

func (e *Editor) paste(after bool, n int) {
	if e.reg == "" && !e.regLine {
		return
	}
	e.touch()
	text := e.reg
	if e.regLine {
		block := strings.Repeat("\n"+text, n)[1:]
		at := e.row
		if after {
			at++
		}
		var ls [][]rune
		for _, l := range strings.Split(block, "\n") {
			ls = append(ls, []rune(l))
		}
		e.lines = slices.Insert(e.lines, at, ls...)
		e.setCursor(pos{at, e.firstNonBlank(at)})
		return
	}
	at := pos{e.row, e.col}
	if after && len(e.lines[e.row]) > 0 {
		at.col++
	}
	end := e.insertAt(at, strings.Repeat(text, n))
	if strings.Contains(text, "\n") {
		e.setCursor(at)
		return
	}
	e.setCursor(pos{end.row, end.col - 1})
}

// --- visual mode ---

func (e *Editor) visualKey(s string) {
	a, b := pos{e.row, e.col}, e.anchor
	if b.row < a.row || (b.row == a.row && b.col < a.col) {
		a, b = b, a
	}
	kind := inclusive
	if e.mode == VisualLine {
		kind = linewise
	}
	finish := func(op string) {
		e.mode = Normal
		e.operate(op, a, b, kind)
		e.want = e.col
	}
	switch s {
	case "d", "x":
		finish("d")
	case "y":
		finish("y")
	case "c", "s":
		finish("c")
	case "v":
		if e.mode == Visual {
			e.mode = Normal
		} else {
			e.mode = Visual
		}
	case "V":
		if e.mode == VisualLine {
			e.mode = Normal
		} else {
			e.mode = VisualLine
		}
	case "o":
		e.anchor, e.row, e.col = pos{e.row, e.col}, e.anchor.row, e.anchor.col
	}
}

// Selection reports the selected range, if any, with inclusive end columns.
func (e *Editor) selection() (a, b pos, ok bool) {
	if e.mode != Visual && e.mode != VisualLine {
		return pos{}, pos{}, false
	}
	a, b = pos{e.row, e.col}, e.anchor
	if b.row < a.row || (b.row == a.row && b.col < a.col) {
		a, b = b, a
	}
	return a, b, true
}

// --- motions ---

func classOf(r rune) int {
	switch {
	case unicode.IsSpace(r):
		return 0
	case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_':
		return 1
	}
	return 2
}

// at returns the rune at p; the end of a line reads as a newline.
func (e *Editor) at(p pos) rune {
	if p.col >= len(e.lines[p.row]) {
		return '\n'
	}
	return e.lines[p.row][p.col]
}

func (e *Editor) advance(p pos) (pos, bool) {
	switch {
	case p.col < len(e.lines[p.row]):
		return pos{p.row, p.col + 1}, true
	case p.row < len(e.lines)-1:
		return pos{p.row + 1, 0}, true
	}
	return p, false
}

func (e *Editor) wordForward(p pos) pos {
	origin := p
	if c := classOf(e.at(p)); c != 0 {
		for ok := true; ok && classOf(e.at(p)) == c; {
			p, ok = e.advance(p)
		}
	}
	for {
		if classOf(e.at(p)) != 0 || (len(e.lines[p.row]) == 0 && p != origin) {
			return p
		}
		next, ok := e.advance(p)
		if !ok {
			return p
		}
		p = next
	}
}

func (e *Editor) wordEnd(p pos) pos {
	p, ok := e.advance(p)
	for ok && classOf(e.at(p)) == 0 {
		p, ok = e.advance(p)
	}
	c := classOf(e.at(p))
	for {
		next, ok := e.advance(p)
		if !ok || classOf(e.at(next)) != c {
			return p
		}
		p = next
	}
}

func (e *Editor) wordBack(p pos) pos {
	back := func(p pos) (pos, bool) {
		switch {
		case p.col > 0:
			return pos{p.row, p.col - 1}, true
		case p.row > 0:
			return pos{p.row - 1, len(e.lines[p.row-1])}, true
		}
		return p, false
	}
	p, ok := back(p)
	for ok && classOf(e.at(p)) == 0 && len(e.lines[p.row]) > 0 {
		p, ok = back(p)
	}
	c := classOf(e.at(p))
	for p.col > 0 && classOf(e.lines[p.row][p.col-1]) == c && c != 0 {
		p.col--
	}
	return p
}

func (e *Editor) motion(key string, n int, hasCount, op bool) (pos, int, bool) {
	line := e.lines[e.row]
	last := len(e.lines) - 1
	cur := pos{e.row, e.col}
	switch key {
	case "h":
		return pos{e.row, max(e.col-n, 0)}, exclusive, e.col > 0
	case "l":
		limit := max(len(line)-1, 0)
		if op {
			limit = len(line)
		}
		return pos{e.row, min(e.col+n, limit)}, exclusive, e.col < limit
	case "j":
		return pos{min(e.row+n, last), e.col}, linewise, e.row < last
	case "k":
		return pos{max(e.row-n, 0), e.col}, linewise, e.row > 0
	case "0":
		return pos{e.row, 0}, exclusive, true
	case "^":
		return pos{e.row, e.firstNonBlank(e.row)}, exclusive, true
	case "$":
		return pos{e.row, max(len(line)-1, 0)}, inclusive, len(line) > 0
	case "G":
		r := last
		if hasCount {
			r = min(n-1, last)
		}
		return pos{r, 0}, linewise, true
	case "gg":
		r := 0
		if hasCount {
			r = min(n-1, last)
		}
		return pos{r, 0}, linewise, true
	case "w":
		p := cur
		for range n {
			p = e.wordForward(p)
		}
		if op && p.row > e.row {
			p = pos{e.row, len(line)}
		}
		return p, exclusive, true
	case "e":
		p := cur
		for range n {
			p = e.wordEnd(p)
		}
		return p, inclusive, true
	case "b":
		p := cur
		for range n {
			p = e.wordBack(p)
		}
		return p, exclusive, p != cur
	case "}", "{":
		step := 1
		if key == "{" {
			step = -1
		}
		r := e.row
		for range n {
			for r += step; r > 0 && r < last && len(e.lines[r]) != 0; r += step {
			}
			if r <= 0 || r >= last {
				r = min(max(r, 0), last)
				break
			}
		}
		if r == last && len(e.lines[r]) != 0 && step == 1 {
			return pos{r, len(e.lines[r])}, exclusive, true
		}
		return pos{r, 0}, exclusive, true
	}
	return pos{}, exclusive, false
}

// wordObject returns the exclusive range of the word under the cursor.
func (e *Editor) wordObject(inner bool) (pos, pos, bool) {
	line := e.lines[e.row]
	if len(line) == 0 {
		return pos{}, pos{}, false
	}
	c := classOf(line[e.col])
	a, b := e.col, e.col+1
	for a > 0 && classOf(line[a-1]) == c {
		a--
	}
	for b < len(line) && classOf(line[b]) == c {
		b++
	}
	if !inner {
		if b < len(line) && classOf(line[b]) == 0 {
			for b < len(line) && classOf(line[b]) == 0 {
				b++
			}
		} else {
			for a > 0 && classOf(line[a-1]) == 0 {
				a--
			}
		}
	}
	return pos{e.row, a}, pos{e.row, b}, true
}
