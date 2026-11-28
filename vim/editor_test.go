package vim

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

var special = map[string]tea.KeyMsg{
	"esc":       {Type: tea.KeyEsc},
	"enter":     {Type: tea.KeyEnter},
	"backspace": {Type: tea.KeyBackspace},
	"left":      {Type: tea.KeyLeft},
	"space":     {Type: tea.KeySpace, Runes: []rune{' '}},
}

// press sends keys; each argument is one key press.
func press(e *Editor, keys ...string) tea.Cmd {
	var cmd tea.Cmd
	for _, k := range keys {
		msg, ok := special[k]
		if !ok {
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		}
		if c := e.Update(msg); c != nil {
			cmd = c
		}
	}
	return cmd
}

func typed(e *Editor, s string) {
	for _, r := range s {
		if r == ' ' {
			press(e, "space")
		} else {
			press(e, string(r))
		}
	}
}

func check(t *testing.T, e *Editor, want string) {
	t.Helper()
	if got := e.Text(); got != want {
		t.Errorf("text = %q, want %q", got, want)
	}
}

func TestAccentedTextIsEditedByRune(t *testing.T) {
	e := New("ação")
	press(e, "l", "l", "x")
	check(t, e, "aço")

	e = New("ação")
	e.EnterInsert(0, 3)
	press(e, "backspace")
	check(t, e, "aço")

	e = New("ação")
	e.EnterInsert(0, 4)
	typed(e, "é")
	check(t, e, "açãoé")
}

func TestDeleteLinePasteUndo(t *testing.T) {
	e := New("one\ntwo\nthree")
	press(e, "d", "d", "p")
	check(t, e, "two\none\nthree")
	press(e, "u")
	check(t, e, "two\nthree")
	press(e, "u")
	check(t, e, "one\ntwo\nthree")
}

func TestDeleteWordStopsAtEndOfLine(t *testing.T) {
	e := New("um dois\ntres")
	press(e, "w", "d", "w")
	check(t, e, "um \ntres")
}

func TestChangeInnerWord(t *testing.T) {
	e := New("hello world")
	press(e, "w", "c", "i", "w")
	typed(e, "there")
	press(e, "esc")
	check(t, e, "hello there")
	press(e, "u")
	check(t, e, "hello world")
}

func TestVisualDelete(t *testing.T) {
	e := New("one two three")
	press(e, "v", "e", "d")
	check(t, e, " two three")
}

func TestCountedDelete(t *testing.T) {
	e := New("abcdef")
	press(e, "3", "x")
	check(t, e, "def")
}

func TestEnterContinuesBullets(t *testing.T) {
	e := New("- one")
	e.EnterInsert(0, 5)
	press(e, "enter")
	typed(e, "two")
	check(t, e, "- one\n- two")
	press(e, "enter", "enter")
	check(t, e, "- one\n- two\n")
}

func TestOneUndoPerInsertSession(t *testing.T) {
	e := New("")
	press(e, "i")
	typed(e, "abc")
	press(e, "esc", "u")
	check(t, e, "")
}

func TestWriteQuitCommand(t *testing.T) {
	e := New("x")
	cmd := press(e, ":", "w", "q", "enter")
	if cmd == nil {
		t.Fatal("no command emitted")
	}
	if msg, ok := cmd().(CommandMsg); !ok || msg.Name != "wq" {
		t.Errorf("got %#v, want CommandMsg{wq}", cmd())
	}
}

func TestViewWrapsLongLinesWithinSize(t *testing.T) {
	e := New(strings.Repeat("palavra ", 30))
	e.SetSize(20, 6)
	lines := strings.Split(e.View(), "\n")
	if len(lines) != 6 {
		t.Fatalf("got %d rows, want 6", len(lines))
	}
	for _, l := range lines {
		if w := lipgloss.Width(l); w > 20 {
			t.Errorf("row %q is %d wide, want <= 20", l, w)
		}
	}
}
