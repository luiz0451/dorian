package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var day = time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)

func TestSlugifyStripsAccents(t *testing.T) {
	if got := slugify("Métricas de Estudo: ação!"); got != "metricas-de-estudo-acao" {
		t.Errorf("slug = %q", got)
	}
	if got := slugify("???"); got != "post" {
		t.Errorf("empty slug = %q, want post", got)
	}
}

func TestNewPostMatchesBlogSchema(t *testing.T) {
	dir := t.TempDir()
	path, err := newPost(dir, `Ele disse: "oi"`, "resumo", "go, tui", day)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(path) != "2026-11-28-ele-disse-oi.md" {
		t.Errorf("file name = %s", filepath.Base(path))
	}
	data, _ := os.ReadFile(path)
	meta, err := parseMeta(string(data))
	if err != nil {
		t.Fatal(err)
	}
	if meta.Title != `Ele disse: "oi"` || !meta.Draft || len(meta.Tags) != 2 || meta.PublishDate.Format(dateLayout) != "2026-11-28" {
		t.Errorf("meta = %+v", meta)
	}

	again, _ := newPost(dir, `Ele disse: "oi"`, "", "", day)
	if filepath.Base(again) != "2026-11-28-ele-disse-oi-2.md" {
		t.Errorf("second post = %s, want -2 suffix", filepath.Base(again))
	}
}

func TestTogglePublish(t *testing.T) {
	text := "---\ntitle: x\ndate: 2026-01-01\npublishDate: 2026-01-01\ndraft: true\n---\n\nbody\ndraft: true\n"
	changes, nowDraft, err := togglePublish(text, day)
	if err != nil || nowDraft {
		t.Fatalf("err=%v nowDraft=%v, want published", err, nowDraft)
	}
	if changes[4] != "draft: false" || changes[3] != "publishDate: 2026-11-28" || len(changes) != 2 {
		t.Errorf("changes = %v", changes)
	}

	back := "---\ndraft: false\npublishDate: 2026-01-01\n---\n"
	changes, nowDraft, _ = togglePublish(back, day)
	if !nowDraft || changes[1] != "draft: true" || len(changes) != 1 {
		t.Errorf("unpublish: changes=%v nowDraft=%v", changes, nowDraft)
	}

	if _, _, err := togglePublish("no frontmatter", day); err == nil {
		t.Error("want error without frontmatter")
	}
}

func TestListPostsNewestFirstAndSurvivesBrokenFrontmatter(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) { os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644) }
	write("a.md", "---\ntitle: Old\ndate: 2026-01-01\n---\n")
	write("b.md", "---\ntitle: New\ndate: 2026-06-01\n---\n")
	write("c.md", "just text")
	posts, err := listPosts(dir)
	if err != nil || len(posts) != 3 {
		t.Fatalf("posts=%d err=%v", len(posts), err)
	}
	if posts[0].Title != "New" || posts[1].Title != "Old" || posts[2].DisplayTitle() != "c" {
		t.Errorf("order = %s, %s, %s", posts[0].DisplayTitle(), posts[1].DisplayTitle(), posts[2].DisplayTitle())
	}
}

func TestBodyStartRowAndWordCount(t *testing.T) {
	text := "---\ntitle: x\n---\n\none two\nthree"
	if got := bodyStartRow(text); got != 4 {
		t.Errorf("body row = %d, want 4", got)
	}
	if got := countWords(text); got != 3 {
		t.Errorf("words = %d, want 3 (frontmatter excluded)", got)
	}
	if readingMinutes(401) != 3 {
		t.Error("401 words should round up to 3 minutes")
	}
}

func TestImportImageCopiesAndLinksRelativeToPost(t *testing.T) {
	blog := t.TempDir()
	posts := filepath.Join(blog, "src", "content", "posts")
	os.MkdirAll(posts, 0o755)
	src := filepath.Join(t.TempDir(), "my pic.png")
	os.WriteFile(src, []byte("png-bytes"), 0o644)
	post := filepath.Join(posts, "p.md")

	rel, err := importImage(blog, post, strings.ReplaceAll(src, " ", `\ `))
	if err != nil || rel != "../../assets/img/my pic.png" {
		t.Fatalf("rel=%q err=%v", rel, err)
	}
	again, _ := importImage(blog, post, src)
	if again != rel {
		t.Errorf("same file imported twice gave %q, want reuse of %q", again, rel)
	}
	os.WriteFile(src, []byte("other-bytes"), 0o644)
	other, _ := importImage(blog, post, src)
	if other != "../../assets/img/my pic-2.png" {
		t.Errorf("different content with same name gave %q", other)
	}
	if _, err := importImage(blog, post, "notes.txt"); err == nil {
		t.Error("want error for non-image")
	}
}
