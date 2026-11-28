package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type keyBinding = key.Binding

var (
	keyNew  = key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "new post"))
	keyQuit = key.NewBinding(key.WithKeys("q"), key.WithHelp("q", "quit"))
)

func blogDir() (string, error) {
	if len(os.Args) > 2 {
		return "", fmt.Errorf("usage: dorian [blog-dir]")
	}
	if len(os.Args) == 2 {
		return filepath.Abs(os.Args[1])
	}
	if dir := os.Getenv("DORIAN_BLOG"); dir != "" {
		return dir, nil
	}
	home, err := os.UserHomeDir()
	return filepath.Join(home, "git", "github", "blog"), err
}

func main() {
	blog, err := blogDir()
	if err == nil {
		postsDir := filepath.Join(blog, "src", "content", "posts")
		if _, err = os.Stat(postsDir); err == nil {
			_, err = tea.NewProgram(newModel(blog, postsDir, lipgloss.HasDarkBackground()), tea.WithAltScreen()).Run()
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
