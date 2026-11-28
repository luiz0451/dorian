package main

import (
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/luizgustavo/dorian/vim"
)

type screen int

const (
	listScreen screen = iota
	formScreen
	editScreen
)

// postItem is one list row. A nil post is the "New post" entry.
type postItem struct{ post *Post }

func (i postItem) Title() string {
	if i.post == nil {
		return "+ New post"
	}
	if i.post.Draft {
		return "[draft] " + i.post.DisplayTitle()
	}
	return i.post.DisplayTitle()
}

func (i postItem) Description() string {
	if i.post == nil {
		return "start a draft: title, description, tags"
	}
	parts := []string{i.post.Date.Format(dateLayout)}
	if len(i.post.Tags) > 0 {
		parts = append(parts, "#"+strings.Join(i.post.Tags, " #"))
	}
	return strings.Join(parts, " · ")
}

func (i postItem) FilterValue() string {
	if i.post == nil {
		return "new post"
	}
	return i.post.DisplayTitle() + " " + strings.Join(i.post.Tags, " ")
}

var formLabels = [3]string{"Title", "Description", "Tags (comma separated)"}

type formModel struct {
	inputs [3]textinput.Model
	focus  int
	err    string
}

func newForm() formModel {
	var f formModel
	for i := range f.inputs {
		in := textinput.New()
		in.Prompt = ""
		in.CharLimit = 200
		in.Width = 60
		f.inputs[i] = in
	}
	f.inputs[0].Focus()
	return f
}

func (f *formModel) setFocus(i int) tea.Cmd {
	f.focus = (i + len(f.inputs)) % len(f.inputs)
	var cmd tea.Cmd
	for j := range f.inputs {
		if j == f.focus {
			cmd = f.inputs[j].Focus()
		} else {
			f.inputs[j].Blur()
		}
	}
	return cmd
}

func (f formModel) view() string {
	var sb strings.Builder
	sb.WriteString(titleStyle.Render("New post") + "\n\n")
	for i, in := range f.inputs {
		sb.WriteString(metaStyle.Render(formLabels[i]) + "\n" + in.View() + "\n\n")
	}
	if f.err != "" {
		sb.WriteString(noticeStyle.Render(f.err) + "\n\n")
	}
	sb.WriteString(footerStyle.Render("tab next · enter create · esc cancel"))
	return sb.String()
}

type model struct {
	blog     string
	postsDir string
	screen   screen
	width    int
	height   int
	pv       *previewer
	list     list.Model
	form     formModel
	edit     editModel
	err      string
}

func newModel(blog, postsDir string, dark bool) model {
	l := list.New(nil, list.NewDefaultDelegate(), 0, 0)
	l.Title = "dorian · posts"
	l.DisableQuitKeybindings()
	l.SetShowStatusBar(false)
	l.AdditionalShortHelpKeys = func() []keyBinding {
		return []keyBinding{keyNew, keyQuit}
	}
	m := model{blog: blog, postsDir: postsDir, pv: newPreviewer(dark), list: l}
	m.reloadList()
	return m
}

func (m *model) reloadList() {
	posts, err := listPosts(m.postsDir)
	if err != nil {
		m.err = err.Error()
	}
	items := []list.Item{postItem{}}
	for i := range posts {
		items = append(items, postItem{&posts[i]})
	}
	m.list.SetItems(items)
}

func (m model) Init() tea.Cmd { return nil }

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.list.SetSize(msg.Width, msg.Height)
		if m.screen == editScreen {
			m.edit.layout(msg.Width, msg.Height)
		}
		return m, nil
	case closeMsg:
		m.screen = listScreen
		m.reloadList()
		return m, nil
	case autosaveMsg, previewMsg, checkDoneMsg, vim.CommandMsg:
		if m.screen == editScreen {
			return m, m.edit.Update(msg)
		}
		return m, nil
	}

	switch m.screen {
	case editScreen:
		return m, m.edit.Update(msg)
	case formScreen:
		return m.updateForm(msg)
	}
	return m.updateList(msg)
}

func (m model) updateList(msg tea.Msg) (tea.Model, tea.Cmd) {
	if k, ok := msg.(tea.KeyMsg); ok && m.list.FilterState() != list.Filtering {
		switch k.String() {
		case "q", "ctrl+c", "ctrl+q":
			return m, tea.Quit
		case "n":
			return m.openForm()
		case "enter":
			item, _ := m.list.SelectedItem().(postItem)
			if item.post == nil {
				return m.openForm()
			}
			return m.openPost(item.post.Path)
		}
	}
	var cmd tea.Cmd
	m.list, cmd = m.list.Update(msg)
	return m, cmd
}

func (m model) openForm() (tea.Model, tea.Cmd) {
	m.form = newForm()
	m.screen = formScreen
	return m, textinput.Blink
}

func (m model) openPost(path string) (tea.Model, tea.Cmd) {
	em, err := newEditModel(m.blog, path, m.pv)
	if err != nil {
		m.err = err.Error()
		return m, nil
	}
	m.edit = em
	m.edit.layout(m.width, m.height)
	m.screen = editScreen
	return m, textinput.Blink
}

func (m model) updateForm(msg tea.Msg) (tea.Model, tea.Cmd) {
	if k, ok := msg.(tea.KeyMsg); ok {
		switch k.String() {
		case "esc", "ctrl+c":
			m.screen = listScreen
			return m, nil
		case "tab", "down":
			return m, m.form.setFocus(m.form.focus + 1)
		case "shift+tab", "up":
			return m, m.form.setFocus(m.form.focus - 1)
		case "enter":
			if m.form.focus < len(m.form.inputs)-1 {
				return m, m.form.setFocus(m.form.focus + 1)
			}
			title := strings.TrimSpace(m.form.inputs[0].Value())
			if title == "" {
				m.form.err = "title is required"
				return m, m.form.setFocus(0)
			}
			path, err := newPost(m.postsDir, title, strings.TrimSpace(m.form.inputs[1].Value()), m.form.inputs[2].Value(), time.Now())
			if err != nil {
				m.form.err = err.Error()
				return m, nil
			}
			return m.openPost(path)
		}
	}
	var cmd tea.Cmd
	m.form.inputs[m.form.focus], cmd = m.form.inputs[m.form.focus].Update(msg)
	return m, cmd
}

func (m model) View() string {
	switch m.screen {
	case editScreen:
		return m.edit.View()
	case formScreen:
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, m.form.view())
	}
	if m.err != "" {
		return m.list.View() + "\n" + noticeStyle.Render(m.err)
	}
	return m.list.View()
}
