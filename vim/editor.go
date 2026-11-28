// Package vim is a small modal text editor for prose. Columns are rune
// indices, so accented text edits correctly.
package vim

import (
	"slices"
	"strconv"
	"strings"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
)

type Mode int

const (
	Normal Mode = iota
	Insert
	Visual
	VisualLine
	Command
)

func (m Mode) String() string {
	return [...]string{"NORMAL", "INSERT", "VISUAL", "V-LINE", "COMMAND"}[m]
}

// CommandMsg is emitted when an ex command (:w, :q, :wq, :x, :q!) is run.
type CommandMsg struct{ Name string }

type pos struct{ row, col int }

type snapshot struct {
	lines    [][]rune
	row, col int
}

type Editor struct {
	lines    [][]rune
	row, col int
	want     int // column kept across vertical moves
	mode     Mode
	anchor   pos // visual selection start
	keys     string
	count    string
	cmd      []rune
	msg      string
	reg      string
	regLine  bool
	undo     []snapshot
	redo     []snapshot
	grouped  bool
	width    int
	height   int
	top      int
	frontEnd int // last row of the frontmatter block, -1 if none
}

func New(text string) *Editor {
	e := &Editor{frontEnd: -1}
	e.SetText(text)
	return e
}

func (e *Editor) SetText(text string) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	parts := strings.Split(text, "\n")
	e.lines = make([][]rune, len(parts))
	for i, p := range parts {
		e.lines[i] = []rune(p)
	}
	e.row, e.col, e.want, e.top = 0, 0, 0, 0
	e.undo, e.redo = nil, nil
}

func (e *Editor) Text() string {
	var sb strings.Builder
	for i, l := range e.lines {
		if i > 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString(string(l))
	}
	return sb.String()
}

func (e *Editor) Mode() Mode             { return e.mode }
func (e *Editor) Cursor() (row, col int) { return e.row, e.col }
func (e *Editor) LineCount() int         { return len(e.lines) }
func (e *Editor) Pending() string        { return e.count + e.keys }

func (e *Editor) SetSize(w, h int) { e.width, e.height = w, h }

// SetCursor moves the cursor to (row, col), clamped to the buffer.
func (e *Editor) SetCursor(row, col int) {
	e.setCursor(pos{row, col})
}

// EnterInsert switches to insert mode with the cursor at (row, col).
func (e *Editor) EnterInsert(row, col int) {
	e.row = min(max(row, 0), len(e.lines)-1)
	e.col = min(max(col, 0), len(e.lines[e.row]))
	e.want = e.col
	e.mode = Insert
}

// ReplaceLine swaps one line without moving the cursor, as one undo step.
func (e *Editor) ReplaceLine(row int, text string) {
	e.touch()
	e.lines[row] = []rune(text)
	e.settle()
}

// InsertBlock puts text as its own paragraph below the cursor line.
func (e *Editor) InsertBlock(text string) {
	e.touch()
	block := []string{text, ""}
	if len(e.lines[e.row]) > 0 {
		block = []string{"", text, ""}
	}
	end := pos{e.row, len(e.lines[e.row])}
	e.insertAt(end, "\n"+strings.Join(block, "\n"))
	e.row += len(block) - 1
	e.col, e.want = 0, 0
	e.settle()
	e.grouped = false
}

func (e *Editor) Update(msg tea.Msg) tea.Cmd {
	k, ok := msg.(tea.KeyMsg)
	if !ok {
		return nil
	}
	e.msg = ""
	var cmd tea.Cmd
	switch e.mode {
	case Insert:
		e.insertKey(k)
	case Command:
		cmd = e.commandKey(k)
	default:
		e.normalKey(k)
	}
	if e.mode != Insert && e.keys == "" {
		e.grouped = false
	}
	return cmd
}

// --- undo ---

func (e *Editor) snap() snapshot {
	lines := make([][]rune, len(e.lines))
	for i, l := range e.lines {
		lines[i] = slices.Clone(l)
	}
	return snapshot{lines, e.row, e.col}
}

func (e *Editor) restore(s snapshot) {
	e.lines, e.row, e.col, e.want = s.lines, s.row, s.col, s.col
	e.settle()
}

// touch records an undo point once per command (or per insert session).
func (e *Editor) touch() {
	if e.grouped {
		return
	}
	e.grouped = true
	e.undo = append(e.undo, e.snap())
	e.redo = nil
}

func (e *Editor) undoStep() {
	if len(e.undo) == 0 {
		e.msg = "already at oldest change"
		return
	}
	e.redo = append(e.redo, e.snap())
	last := e.undo[len(e.undo)-1]
	e.undo = e.undo[:len(e.undo)-1]
	e.restore(last)
}

func (e *Editor) redoStep() {
	if len(e.redo) == 0 {
		e.msg = "already at newest change"
		return
	}
	e.undo = append(e.undo, e.snap())
	last := e.redo[len(e.redo)-1]
	e.redo = e.redo[:len(e.redo)-1]
	e.restore(last)
}

// --- cursor helpers ---

func (e *Editor) maxCol() int {
	n := len(e.lines[e.row])
	if e.mode == Insert {
		return n
	}
	return max(n-1, 0)
}

// settle clamps the cursor into the buffer.
func (e *Editor) settle() {
	e.row = min(max(e.row, 0), len(e.lines)-1)
	e.col = min(max(e.col, 0), e.maxCol())
}

func (e *Editor) setCursor(p pos) {
	e.row, e.col = p.row, p.col
	e.settle()
	e.want = e.col
}

func (e *Editor) moveVert(row int) {
	e.row = min(max(row, 0), len(e.lines)-1)
	e.col = min(e.want, e.maxCol())
}

func (e *Editor) firstNonBlank(row int) int {
	for i, r := range e.lines[row] {
		if !unicode.IsSpace(r) {
			return i
		}
	}
	return max(len(e.lines[row])-1, 0)
}

// --- text primitives ---

func (e *Editor) insertAt(p pos, s string) pos {
	parts := strings.Split(s, "\n")
	line := e.lines[p.row]
	tail := slices.Clone(line[p.col:])
	first := append(slices.Clone(line[:p.col]), []rune(parts[0])...)
	if len(parts) == 1 {
		e.lines[p.row] = append(first, tail...)
		return pos{p.row, len(first)}
	}
	block := [][]rune{first}
	for _, mid := range parts[1 : len(parts)-1] {
		block = append(block, []rune(mid))
	}
	last := []rune(parts[len(parts)-1])
	end := pos{p.row + len(parts) - 1, len(last)}
	block = append(block, append(last, tail...))
	e.lines = slices.Replace(e.lines, p.row, p.row+1, block...)
	return end
}

func (e *Editor) deleteRange(a, b pos) {
	merged := append(slices.Clone(e.lines[a.row][:a.col]), e.lines[b.row][b.col:]...)
	e.lines = slices.Replace(e.lines, a.row, b.row+1, merged)
}

func (e *Editor) textRange(a, b pos) string {
	if a.row == b.row {
		return string(e.lines[a.row][a.col:b.col])
	}
	var sb strings.Builder
	sb.WriteString(string(e.lines[a.row][a.col:]))
	for r := a.row + 1; r < b.row; r++ {
		sb.WriteByte('\n')
		sb.WriteString(string(e.lines[r]))
	}
	sb.WriteByte('\n')
	sb.WriteString(string(e.lines[b.row][:b.col]))
	return sb.String()
}

// --- insert mode ---

func listPrefix(line []rune) (prefix string, next string) {
	s := string(line)
	trimmed := strings.TrimLeft(s, " ")
	indent := s[:len(s)-len(trimmed)]
	for _, m := range []string{"- ", "* ", "> "} {
		if strings.HasPrefix(trimmed, m) {
			return indent + m, indent + m
		}
	}
	digits := 0
	for digits < len(trimmed) && trimmed[digits] >= '0' && trimmed[digits] <= '9' {
		digits++
	}
	if digits > 0 && digits < 6 && strings.HasPrefix(trimmed[digits:], ". ") {
		n, _ := strconv.Atoi(trimmed[:digits])
		return indent + trimmed[:digits] + ". ", indent + strconv.Itoa(n+1) + ". "
	}
	return "", ""
}

func (e *Editor) typeText(s string) {
	e.touch()
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	end := e.insertAt(pos{e.row, e.col}, s)
	e.row, e.col, e.want = end.row, end.col, end.col
}

func (e *Editor) insertKey(k tea.KeyMsg) {
	switch k.Type {
	case tea.KeyEsc:
		e.mode = Normal
		e.col = max(e.col-1, 0)
		e.settle()
		e.want = e.col
	case tea.KeyRunes:
		if !k.Alt {
			e.typeText(string(k.Runes))
		}
	case tea.KeySpace:
		e.typeText(" ")
	case tea.KeyTab:
		e.typeText("    ")
	case tea.KeyEnter:
		e.enter()
	case tea.KeyBackspace:
		e.backspace()
	case tea.KeyCtrlW:
		e.deleteWordBack()
	case tea.KeyDelete:
		e.deleteForward()
	case tea.KeyLeft:
		e.setCursor(e.stepBack(pos{e.row, e.col}))
	case tea.KeyRight:
		if e.col < len(e.lines[e.row]) {
			e.setCursor(pos{e.row, e.col + 1})
		} else if e.row < len(e.lines)-1 {
			e.setCursor(pos{e.row + 1, 0})
		}
	case tea.KeyUp:
		e.moveVert(e.row - 1)
	case tea.KeyDown:
		e.moveVert(e.row + 1)
	case tea.KeyHome:
		e.setCursor(pos{e.row, 0})
	case tea.KeyEnd:
		e.setCursor(pos{e.row, len(e.lines[e.row])})
	}
}

func (e *Editor) stepBack(p pos) pos {
	if p.col > 0 {
		return pos{p.row, p.col - 1}
	}
	if p.row > 0 {
		return pos{p.row - 1, len(e.lines[p.row-1])}
	}
	return p
}

func (e *Editor) enter() {
	e.touch()
	line := e.lines[e.row]
	prefix, next := listPrefix(line)
	switch {
	case prefix != "" && strings.TrimSpace(string(line)) == strings.TrimSpace(prefix):
		e.lines[e.row] = nil // empty bullet: leave the list
		e.col = 0
	case prefix != "" && e.col >= len([]rune(prefix)):
		end := e.insertAt(pos{e.row, e.col}, "\n"+next)
		e.row, e.col = end.row, end.col
	default:
		end := e.insertAt(pos{e.row, e.col}, "\n")
		e.row, e.col = end.row, end.col
	}
	e.want = e.col
}

func (e *Editor) backspace() {
	if e.col == 0 && e.row == 0 {
		return
	}
	e.touch()
	a := e.stepBack(pos{e.row, e.col})
	e.deleteRange(a, pos{e.row, e.col})
	e.row, e.col, e.want = a.row, a.col, a.col
}

func (e *Editor) deleteForward() {
	line := e.lines[e.row]
	switch {
	case e.col < len(line):
		e.touch()
		e.deleteRange(pos{e.row, e.col}, pos{e.row, e.col + 1})
	case e.row < len(e.lines)-1:
		e.touch()
		e.deleteRange(pos{e.row, e.col}, pos{e.row + 1, 0})
	}
}

func (e *Editor) deleteWordBack() {
	a := e.wordBack(pos{e.row, e.col})
	if a == (pos{e.row, e.col}) {
		return
	}
	e.touch()
	e.deleteRange(a, pos{e.row, e.col})
	e.row, e.col, e.want = a.row, a.col, a.col
}

// --- ex commands ---

func (e *Editor) commandKey(k tea.KeyMsg) tea.Cmd {
	switch k.Type {
	case tea.KeyEsc:
		e.mode = Normal
	case tea.KeyBackspace:
		if len(e.cmd) == 0 {
			e.mode = Normal
			return nil
		}
		e.cmd = e.cmd[:len(e.cmd)-1]
	case tea.KeyRunes:
		e.cmd = append(e.cmd, k.Runes...)
	case tea.KeySpace:
		e.cmd = append(e.cmd, ' ')
	case tea.KeyEnter:
		name := strings.TrimSpace(string(e.cmd))
		e.mode = Normal
		switch name {
		case "w", "write", "q", "quit", "wq", "x", "q!", "quit!":
			return func() tea.Msg { return CommandMsg{Name: name} }
		}
		if n, err := strconv.Atoi(name); err == nil {
			e.setCursor(pos{n - 1, 0})
			e.col = e.firstNonBlank(e.row)
			return nil
		}
		e.msg = "not an editor command: " + name
	}
	return nil
}
