package main

import (
	"strings"

	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/lipgloss"
)

var (
	titleStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#8839ef", Dark: "#c6a0f6"})
	metaStyle  = lipgloss.NewStyle().Faint(true)
	draftBadge = lipgloss.NewStyle().Bold(true).Padding(0, 1).
			Foreground(lipgloss.Color("0")).Background(lipgloss.Color("214"))
	liveBadge = lipgloss.NewStyle().Bold(true).Padding(0, 1).
			Foreground(lipgloss.Color("0")).Background(lipgloss.Color("78"))
)

// previewer turns a post into styled terminal text. Images show as alt text.
// Glamour renderers are cached per width because building one is slow.
type previewer struct {
	dark      bool
	renderers map[int]*glamour.TermRenderer
}

func newPreviewer(dark bool) *previewer {
	return &previewer{dark: dark, renderers: map[int]*glamour.TermRenderer{}}
}

func (p *previewer) toggleTheme() {
	p.dark = !p.dark
	p.renderers = map[int]*glamour.TermRenderer{}
}

func (p *previewer) renderer(width int) (*glamour.TermRenderer, error) {
	if r, ok := p.renderers[width]; ok {
		return r, nil
	}
	style := "light"
	if p.dark {
		style = "dark"
	}
	r, err := glamour.NewTermRenderer(glamour.WithStandardStyle(style), glamour.WithWordWrap(width))
	if err == nil {
		p.renderers[width] = r
	}
	return r, err
}

func (p *previewer) header(text string, width int) string {
	meta, err := parseMeta(text)
	if err != nil {
		return ""
	}
	badge := liveBadge.Render("PUBLISHED")
	if meta.Draft {
		badge = draftBadge.Render("DRAFT")
	}
	info := []string{meta.PublishDate.Format(dateLayout)}
	if len(meta.Tags) > 0 {
		info = append(info, "#"+strings.Join(meta.Tags, " #"))
	}
	wrap := lipgloss.NewStyle().Width(width - 4).PaddingLeft(2)
	out := wrap.Render(titleStyle.Render(meta.Title)) + "\n" +
		wrap.Render(badge+" "+metaStyle.Render(strings.Join(info, " · ")))
	if meta.Description != "" {
		out += "\n" + wrap.Render(metaStyle.Italic(true).Render(meta.Description))
	}
	return out + "\n"
}

func (p *previewer) render(text string, width int) (string, int) {
	width = max(width, 20)
	r, err := p.renderer(width)
	if err != nil {
		return err.Error(), 0
	}
	body := text
	if _, closeRow := splitFrontmatter(text); closeRow >= 0 {
		body = strings.Join(strings.Split(text, "\n")[closeRow+1:], "\n")
	}
	out, err := r.Render(body)
	if err != nil {
		return err.Error(), 0
	}
	header := p.header(text, width)
	return header + out, strings.Count(header, "\n")
}
