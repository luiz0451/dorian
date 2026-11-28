# dorian

A terminal app for writing blog posts. Editor on the left, rendered markdown preview on the right, vim keys, no browser.

It is built for an [Astro](https://astro.build) blog with a `posts` content collection (`src/content/posts/*.md`). It reads and writes the frontmatter that collection expects.

## Features

- Post list, newest first, with draft markers and filtering (`/`)
- New post form: title, description, tags. Creates `YYYY-MM-DD-slug.md` as a draft
- Split view: vim editor and live markdown preview that follows your cursor
- Frontmatter shown as a header in the preview (title, tags, draft or published)
- Autosave, plus a prompt before closing with unsaved changes
- Publish toggle: flips `draft` and sets `publishDate`
- Content check: runs the blog's own `bun run content:check`
- Insert image: copies a file into `src/assets/img/` and links it
- Light and dark preview, word count and reading time

Images show as alt text in the preview.

## Install

Needs Go 1.26 or newer (see `go.mod`).

```sh
go install github.com/luiz0451/dorian@latest
```

Or from source:

```sh
git clone https://github.com/luiz0451/dorian.git
cd dorian
go build -o dorian .
```

Use a terminal with a UTF-8 locale.

## Usage

```sh
dorian [blog-dir]
```

The blog directory is, in order: the argument, `$DORIAN_BLOG`, then `~/git/github/blog`. It must contain `src/content/posts/`.

### Blog layout it expects

| Path | Use |
|---|---|
| `src/content/posts/*.md` | Posts |
| `src/assets/img/` | Images, linked as `../../assets/img/<file>` |
| `package.json` script `content:check` | Used by `ctrl+o`, needs `bun` in `PATH` |

Frontmatter fields: `title`, `description`, `tldr`, `date`, `publishDate`, `draft`, `tags`.

## Keys

A post opens in vim normal mode. Press `i` to type.

| Key | Action |
|---|---|
| `ctrl+s` | Save |
| `ctrl+q` | Close the post (asks if unsaved) |
| `ctrl+p` | Toggle draft and published |
| `ctrl+o` | Save and run `bun run content:check` |
| `ctrl+g` | Insert image: paste or drop a file path |
| `ctrl+t` | Light or dark preview |
| `ctrl+e` / `ctrl+y` | Scroll the preview 3 lines (normal mode) |
| `ctrl+f` / `ctrl+b` | Scroll the preview one page (normal mode) |
| `?` | Help (normal mode) |

In the list: `enter` opens, `n` creates a post, `/` filters, `q` quits.

### Vim

Normal, insert, visual (`v`, `V`) and command modes. Columns are counted in characters, so accented text edits correctly.

| Area | Supported |
|---|---|
| Motions | `h j k l`, `w b e`, `0 ^ $`, `gg G`, `{ }`, `ctrl+d`, `ctrl+u`, counts |
| Edit | `x X D C s S`, `dd cc yy Y`, `d c y` with any motion, `diw ciw daw`, `r`, `J`, `p P` |
| Insert | `i a I A o O`. Enter continues `-`, `*`, `>` and numbered lists |
| Undo | `u`, `ctrl+r`. One insert session is one undo step |
| Commands | `:w`, `:q`, `:wq`, `:x`, `:q!`, `:<line number>` |

Not supported: `.` repeat, `/` search, `f` and `t`, registers, macros, other text objects.

## Limits

- The preview is a terminal approximation. Math (KaTeX) and code blocks (expressive-code) do not render the way the site does.
- Preview scrolling follows the cursor by character position, so it can be a few lines off on long tables and code blocks.

## Development

```sh
go run . /path/to/blog     # run against a blog
go vet ./...
go test ./...
```

To try it without a real blog:

```sh
mkdir -p /tmp/blog/src/content/posts
go run . /tmp/blog
```

| File | Role |
|---|---|
| `main.go` | Entry point, blog directory lookup |
| `app.go` | Screens: post list, new post form, routing |
| `edit.go` | Editor screen: panes, autosave, publish, check, image import, scroll sync |
| `post.go` | Post files: listing, frontmatter, new post, publish toggle |
| `preview.go` | Markdown preview with glamour, frontmatter header |
| `vim/` | The modal editor, independent of the rest. Tests drive it with key presses |

Built with [Bubble Tea](https://github.com/charmbracelet/bubbletea), [Bubbles](https://github.com/charmbracelet/bubbles), [Lip Gloss](https://github.com/charmbracelet/lipgloss) and [Glamour](https://github.com/charmbracelet/glamour). The editor is custom because the available Bubble Tea vim component indexes text by byte and corrupts accented characters.

## License

GPL-3.0. See [LICENSE](LICENSE).
