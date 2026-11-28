package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
	"gopkg.in/yaml.v3"
)

const dateLayout = "2006-01-02"

// Meta is the frontmatter of a post, matching the blog's content schema.
type Meta struct {
	Title       string    `yaml:"title"`
	Description string    `yaml:"description"`
	Date        time.Time `yaml:"date"`
	PublishDate time.Time `yaml:"publishDate"`
	Draft       bool      `yaml:"draft"`
	Tags        []string  `yaml:"tags"`
}

type Post struct {
	Path string
	Meta
}

func (p Post) DisplayTitle() string {
	if p.Title != "" {
		return p.Title
	}
	return strings.TrimSuffix(filepath.Base(p.Path), ".md")
}

// splitFrontmatter returns the YAML between the leading --- fences and the
// row (0-based) of the closing fence. row is -1 when there is no frontmatter.
func splitFrontmatter(text string) (yamlText string, closeRow int) {
	lines := strings.Split(text, "\n")
	if len(lines) == 0 || strings.TrimRight(lines[0], " \r") != "---" {
		return "", -1
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimRight(lines[i], " \r") == "---" {
			return strings.Join(lines[1:i], "\n"), i
		}
	}
	return "", -1
}

func parseMeta(text string) (Meta, error) {
	front, row := splitFrontmatter(text)
	if row < 0 {
		return Meta{}, errors.New("no frontmatter")
	}
	var m Meta
	return m, yaml.Unmarshal([]byte(front), &m)
}

// bodyStartRow is the first row after the frontmatter, skipping one blank row.
func bodyStartRow(text string) int {
	_, row := splitFrontmatter(text)
	if row < 0 {
		return 0
	}
	row++
	lines := strings.Split(text, "\n")
	if row < len(lines) && strings.TrimSpace(lines[row]) == "" {
		row++
	}
	return min(row, len(lines)-1)
}

func listPosts(dir string) ([]Post, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.md"))
	if err != nil {
		return nil, err
	}
	posts := make([]Post, 0, len(files))
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		meta, _ := parseMeta(string(data)) // a broken post still shows up, by file name
		posts = append(posts, Post{Path: f, Meta: meta})
	}
	sort.Slice(posts, func(i, j int) bool {
		if !posts[i].Date.Equal(posts[j].Date) {
			return posts[i].Date.After(posts[j].Date)
		}
		return posts[i].Path > posts[j].Path
	})
	return posts, nil
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// slugify mirrors safeSuffix in the blog's scripts/content.ts.
func slugify(s string) string {
	var sb strings.Builder
	for _, r := range norm.NFD.String(s) {
		if !unicode.Is(unicode.Mn, r) {
			sb.WriteRune(r)
		}
	}
	slug := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(sb.String()), "-"), "-")
	if slug == "" {
		return "post"
	}
	return slug
}

func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func parseTags(s string) []string {
	var tags []string
	for _, t := range strings.Split(s, ",") {
		if t = strings.TrimSpace(t); t != "" {
			tags = append(tags, t)
		}
	}
	return tags
}

// newPost writes a draft to dir as YYYY-MM-DD-slug.md and returns its path.
func newPost(dir, title, description, tags string, now time.Time) (string, error) {
	date := now.Format(dateLayout)
	var path string
	for n := 1; ; n++ {
		suffix := ""
		if n > 1 {
			suffix = fmt.Sprintf("-%d", n)
		}
		path = filepath.Join(dir, date+"-"+slugify(title)+suffix+".md")
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			break
		}
	}
	lines := []string{
		"---",
		"title: " + quote(title),
		"description: " + quote(description),
		"tldr: false",
		"date: " + date,
		"publishDate: " + date,
		"draft: true",
	}
	if list := parseTags(tags); len(list) > 0 {
		quoted := make([]string, len(list))
		for i, t := range list {
			quoted[i] = quote(t)
		}
		lines = append(lines, "tags: ["+strings.Join(quoted, ", ")+"]")
	}
	lines = append(lines, "---", "", "")
	return path, os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o644)
}

var (
	draftLine   = regexp.MustCompile(`^draft:\s*(true|false)\s*$`)
	publishLine = regexp.MustCompile(`^publishDate:`)
)

// togglePublish flips draft in the frontmatter. Publishing also sets
// publishDate to today. It returns the changed rows and whether the post is
// now a draft.
func togglePublish(text string, today time.Time) (changes map[int]string, nowDraft bool, err error) {
	_, closeRow := splitFrontmatter(text)
	if closeRow < 0 {
		return nil, false, errors.New("post has no frontmatter")
	}
	lines := strings.Split(text, "\n")
	draftRow := -1
	for i := 1; i < closeRow; i++ {
		if m := draftLine.FindStringSubmatch(strings.TrimRight(lines[i], " \r")); m != nil {
			draftRow, nowDraft = i, m[1] == "false"
		}
	}
	if draftRow < 0 {
		return nil, false, errors.New("no `draft: true|false` line in frontmatter")
	}
	changes = map[int]string{draftRow: fmt.Sprintf("draft: %t", nowDraft)}
	if !nowDraft {
		for i := 1; i < closeRow; i++ {
			if publishLine.MatchString(lines[i]) {
				changes[i] = "publishDate: " + today.Format(dateLayout)
			}
		}
	}
	return changes, nowDraft, nil
}

func countWords(text string) int {
	_, row := splitFrontmatter(text)
	body := text
	if row >= 0 {
		body = strings.Join(strings.Split(text, "\n")[row+1:], "\n")
	}
	return len(strings.Fields(body))
}

// readingMinutes assumes 200 words per minute.
func readingMinutes(words int) int {
	return (words + 199) / 200
}
