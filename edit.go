package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/luizgustavo/dorian/vim"
)

const (
	autosaveDelay = 2 * time.Second
	previewDelay  = 120 * time.Millisecond
)

// ticket makes every scheduled tick unique, so a stale tick never fires an
// action for a newer edit or another post.
var ticket int

type (
	autosaveMsg  struct{ ticket int }
	previewMsg   struct{ ticket int }
	checkDoneMsg struct {
		out string
		err error
	}
	closeMsg struct{}
)

type promptKind int

const (
	noPrompt promptKind = iota
	quitPrompt
	imagePrompt
)

var (
	footerStyle = lipgloss.NewStyle().Faint(true)
	noticeStyle = lipgloss.NewStyle().Bold(true)
	paneBorder  = lipgloss.NewStyle().Border(lipgloss.NormalBorder(), false, false, false, true).
			BorderForeground(lipgloss.Color("240"))
	helpBox = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(1, 3)
)

const keyHints = "ctrl+s save · ctrl+q close · ctrl+p publish · ctrl+g image · ctrl+o check · ctrl+t theme · ? help"

const helpText = `dorian

Writing
  ctrl+s    save            ctrl+q    close post
  ctrl+p    publish/draft   ctrl+o    run content check
  ctrl+g    insert image    ctrl+t    light/dark preview
  esc       leave insert mode (vim normal mode)
  i / a     back to insert mode

Vim
  h j k l   move            w b e     words
  0 ^ $     line start/end  gg G      top/bottom
  { }       paragraphs      ctrl+d/u  half page
  x dd D    delete          yy p P    copy/paste
  cw ciw    change          u ctrl+r  undo/redo
  o O       open line       J         join lines
  v V       select, then d y c
  ctrl+e/y  scroll preview  ctrl+f/b  preview page
  :w :q :wq :q!             save / close

press any key to close`

type editModel struct {
	blog    string
	path    string
	ed      *vim.Editor
	pv      *previewer
	preview viewport.Model
	input   textinput.Model

	saved       string // text on disk
	previewText string // text behind the preview
	bodyCum     []int  // non-space characters up to each rendered body line
	headerLines int    // rendered lines above the body
	notice      string
	prompt      promptKind
	help        bool
	width       int
	height      int

	autosaveTicket int
	previewTicket  int
}

func newEditModel(blog, path string, pv *previewer) (editModel, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return editModel{}, err
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	ed := vim.New(text)
	ed.SetCursor(bodyStartRow(text), 0)

	in := textinput.New()
	in.Prompt = "image file (drop or paste a path): "
	in.CharLimit = 0
	return editModel{blog: blog, path: path, ed: ed, pv: pv, preview: viewport.New(0, 0), input: in, saved: text}, nil
}

func (m *editModel) layout(width, height int) {
	m.width, m.height = width, height
	paneH := max(height-2, 3)
	m.ed.SetSize(m.editorWidth(), paneH)
	m.preview.Width, m.preview.Height = m.previewWidth()-1, paneH
	m.previewText = "" // wrap width changed: force a re-render
	m.refreshPreview()
}

func (m *editModel) editorWidth() int  { return (m.width - 1) / 2 }
func (m *editModel) previewWidth() int { return m.width - m.editorWidth() }

func (m *editModel) dirty() bool { return m.ed.Text() != m.saved }

func (m *editModel) refreshPreview() {
	text := m.ed.Text()
	if text != m.previewText || m.preview.TotalLineCount() == 0 {
		m.previewText = text
		out, header := m.pv.render(text, m.preview.Width)
		m.preview.SetContent(out)
		m.headerLines = header
		m.bodyCum = cumulativeChars(strings.Split(out, "\n")[header:])
	}
	m.syncScroll()
}

func nonSpace(s string) int {
	n := 0
	for _, r := range s {
		if !unicode.IsSpace(r) {
			n++
		}
	}
	return n
}

func cumulativeChars(lines []string) []int {
	cum := make([]int, len(lines))
	total := 0
	for i, l := range lines {
		total += nonSpace(ansi.Strip(l))
		cum[i] = total
	}
	return cum
}

// syncScroll puts the rendered line holding the same share of the text as
// the cursor a third of the way down the preview. Counting characters, not
// lines, keeps it close when blank lines, tables and code blocks render
// with a different number of lines than they have in the source.
func (m *editModel) syncScroll() {
	text := m.ed.Text()
	lines := strings.Split(text, "\n")
	start := 0
	if _, closeRow := splitFrontmatter(text); closeRow >= 0 {
		start = closeRow + 1
	}
	row, col := m.ed.Cursor()
	if row < start || len(m.bodyCum) == 0 {
		m.preview.SetYOffset(0)
		return
	}
	before, total := 0, 0
	for i := start; i < len(lines); i++ {
		n := nonSpace(lines[i])
		total += n
		switch {
		case i < row:
			before += n
		case i == row:
			runes := []rune(lines[i])
			before += nonSpace(string(runes[:min(col, len(runes))]))
		}
	}
	target := 0
	if total > 0 {
		target = before * m.bodyCum[len(m.bodyCum)-1] / total
	}
	line := m.headerLines + sort.SearchInts(m.bodyCum, target)
	m.preview.SetYOffset(line - m.preview.Height/3)
}

func (m *editModel) scrollPreview(key string) {
	delta := map[string]int{"ctrl+e": 3, "ctrl+y": -3, "ctrl+f": m.preview.Height, "ctrl+b": -m.preview.Height}[key]
	m.preview.SetYOffset(m.preview.YOffset + delta)
}

func (m *editModel) save() {
	text := m.ed.Text()
	if err := os.WriteFile(m.path, []byte(text), 0o644); err != nil {
		m.notice = "save failed: " + err.Error()
		return
	}
	m.saved = text
	m.notice = "saved"
}

func schedule[M tea.Msg](delay time.Duration, ticketRef *int, msg func(int) M) tea.Cmd {
	ticket++
	*ticketRef = ticket
	t := ticket
	return tea.Tick(delay, func(time.Time) tea.Msg { return msg(t) })
}

func (m *editModel) requestClose() tea.Cmd {
	if m.dirty() {
		m.prompt = quitPrompt
		return nil
	}
	return func() tea.Msg { return closeMsg{} }
}

func (m *editModel) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case autosaveMsg:
		if msg.ticket == m.autosaveTicket && m.dirty() {
			m.save()
			m.notice = "autosaved"
		}
		return nil
	case previewMsg:
		if msg.ticket == m.previewTicket {
			m.refreshPreview()
		}
		return nil
	case checkDoneMsg:
		m.notice = checkSummary(msg)
		return nil
	case vim.CommandMsg:
		return m.runCommand(msg.Name)
	case tea.KeyMsg:
		return m.key(msg)
	}
	if m.prompt == imagePrompt { // cursor blink and paste messages
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		return cmd
	}
	return nil
}

func (m *editModel) runCommand(name string) tea.Cmd {
	switch name {
	case "w", "write":
		m.save()
	case "wq", "x":
		m.save()
		return func() tea.Msg { return closeMsg{} }
	case "q", "quit":
		return m.requestClose()
	case "q!", "quit!":
		return func() tea.Msg { return closeMsg{} }
	}
	return nil
}

func (m *editModel) key(k tea.KeyMsg) tea.Cmd {
	if m.help {
		m.help = false
		return nil
	}
	switch m.prompt {
	case quitPrompt:
		return m.quitKey(k)
	case imagePrompt:
		return m.imageKey(k)
	}

	switch k.String() {
	case "ctrl+s":
		m.save()
		return nil
	case "ctrl+q", "ctrl+c":
		return m.requestClose()
	case "ctrl+p":
		m.publish()
		return m.afterEdit()
	case "ctrl+o":
		m.save()
		m.notice = "checking…"
		return runCheck(m.blog)
	case "ctrl+g":
		m.prompt = imagePrompt
		m.input.SetValue("")
		return m.input.Focus()
	case "ctrl+t":
		m.pv.toggleTheme()
		m.previewText = ""
		m.refreshPreview()
		return nil
	case "ctrl+e", "ctrl+y", "ctrl+f", "ctrl+b":
		if m.ed.Mode() == vim.Normal { // vim's window-scroll keys, applied to the preview
			m.scrollPreview(k.String())
			return nil
		}
	case "?":
		if m.ed.Mode() == vim.Normal && m.ed.Pending() == "" {
			m.help = true
			return nil
		}
	}

	cmd := m.ed.Update(k)
	return tea.Batch(cmd, m.afterEdit())
}

// afterEdit schedules the debounced preview refresh and autosave.
func (m *editModel) afterEdit() tea.Cmd {
	m.syncScroll()
	if m.ed.Text() == m.previewText && !m.dirty() {
		return nil
	}
	cmds := []tea.Cmd{schedule(previewDelay, &m.previewTicket, func(t int) previewMsg { return previewMsg{t} })}
	if m.dirty() {
		cmds = append(cmds, schedule(autosaveDelay, &m.autosaveTicket, func(t int) autosaveMsg { return autosaveMsg{t} }))
	}
	return tea.Batch(cmds...)
}

func (m *editModel) quitKey(k tea.KeyMsg) tea.Cmd {
	switch k.String() {
	case "s":
		m.save()
		m.prompt = noPrompt
		return func() tea.Msg { return closeMsg{} }
	case "d":
		return func() tea.Msg { return closeMsg{} }
	case "esc", "c", "ctrl+c", "ctrl+q":
		m.prompt = noPrompt
	}
	return nil
}

func (m *editModel) imageKey(k tea.KeyMsg) tea.Cmd {
	switch k.String() {
	case "esc", "ctrl+c":
		m.prompt = noPrompt
		return nil
	case "enter":
		m.prompt = noPrompt
		m.insertImage(m.input.Value())
		return m.afterEdit()
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(k)
	return cmd
}

func (m *editModel) publish() {
	changes, nowDraft, err := togglePublish(m.ed.Text(), time.Now())
	if err != nil {
		m.notice = err.Error()
		return
	}
	for row, line := range changes {
		m.ed.ReplaceLine(row, line)
	}
	if nowDraft {
		m.notice = "back to draft"
	} else {
		m.notice = "published, publishDate " + time.Now().Format(dateLayout)
	}
}

func (m *editModel) insertImage(raw string) {
	rel, err := importImage(m.blog, m.path, raw)
	if err != nil {
		m.notice = err.Error()
		return
	}
	alt := strings.NewReplacer("-", " ", "_", " ").Replace(strings.TrimSuffix(filepath.Base(rel), filepath.Ext(rel)))
	m.ed.InsertBlock(fmt.Sprintf("![%s](%s)", alt, rel))
	m.notice = "image added: " + rel
}

func runCheck(blog string) tea.Cmd {
	return func() tea.Msg {
		cmd := exec.Command("bun", "run", "content:check")
		cmd.Dir = blog
		out, err := cmd.CombinedOutput()
		return checkDoneMsg{string(out), err}
	}
}

func checkSummary(r checkDoneMsg) string {
	if r.err == nil {
		return "content check passed"
	}
	if errors.Is(r.err, exec.ErrNotFound) {
		return "bun not found in PATH"
	}
	var last string
	for _, l := range strings.Split(ansi.Strip(r.out), "\n") {
		if l = strings.TrimSpace(l); l == "" {
			continue
		}
		last = l
		if strings.Contains(strings.ToLower(l), "error") {
			return l
		}
	}
	return "content check failed: " + last
}

var imageExts = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".svg": true, ".avif": true}

// cleanDroppedPath undoes what terminals do to a dragged file: quotes,
// backslash-escaped spaces and file:// URLs.
func cleanDroppedPath(raw string) string {
	p := strings.TrimSpace(raw)
	p = strings.Trim(p, `"'`)
	p = strings.TrimPrefix(p, "file://")
	p = strings.NewReplacer(`\ `, " ", `\(`, "(", `\)`, ")").Replace(p)
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, p[2:])
		}
	}
	return p
}

// importImage copies src into the blog's image folder and returns the path
// to link from the post, relative to the post file.
func importImage(blog, post, raw string) (string, error) {
	src := cleanDroppedPath(raw)
	if !imageExts[strings.ToLower(filepath.Ext(src))] {
		return "", errors.New("not an image file: " + filepath.Base(src))
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return "", errors.New("cannot read " + src)
	}
	dir := filepath.Join(blog, "src", "assets", "img")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	ext := filepath.Ext(src)
	stem := strings.TrimSuffix(filepath.Base(src), ext)
	dest := filepath.Join(dir, stem+ext)
	for n := 2; ; n++ {
		existing, err := os.ReadFile(dest)
		if errors.Is(err, os.ErrNotExist) {
			if err := os.WriteFile(dest, data, 0o644); err != nil {
				return "", err
			}
			break
		}
		if err == nil && bytes.Equal(existing, data) {
			break // already imported
		}
		dest = filepath.Join(dir, fmt.Sprintf("%s-%d%s", stem, n, ext))
	}
	rel, err := filepath.Rel(filepath.Dir(post), dest)
	return filepath.ToSlash(rel), err
}

func (m *editModel) View() string {
	paneH := max(m.height-2, 3)
	if m.help {
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, helpBox.Render(helpText))
	}
	left := lipgloss.NewStyle().Width(m.editorWidth()).MaxWidth(m.editorWidth()).Height(paneH).MaxHeight(paneH).Render(m.ed.View())
	right := paneBorder.Width(m.previewWidth() - 1).MaxWidth(m.previewWidth()).Height(paneH).MaxHeight(paneH).Render(m.preview.View())
	return lipgloss.JoinHorizontal(lipgloss.Top, left, right) + "\n" + m.statusLine() + "\n" + footerStyle.Render(ansi.Truncate(keyHints, m.width, "…"))
}

func (m *editModel) statusLine() string {
	switch m.prompt {
	case quitPrompt:
		return noticeStyle.Render("unsaved changes: ") + "[s] save and close  [d] discard  [esc] keep editing"
	case imagePrompt:
		return m.input.View()
	}
	state := "saved"
	if m.dirty() {
		state = "● unsaved"
	}
	words := countWords(m.ed.Text())
	line := fmt.Sprintf("%s · %d words · ~%d min read", state, words, readingMinutes(words))
	if m.notice != "" {
		line += " · " + noticeStyle.Render(m.notice)
	}
	return ansi.Truncate(line, m.width, "…")
}
