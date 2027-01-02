<div align="center">

<img src="https://raw.githubusercontent.com/Frank-Loong/Foldship/main/assets/icon.svg" width="84" height="84" alt="Foldship">

# foldship-engine

**Write in Notion. Publish to Hugo, Astro, VitePress, Ghost, or WordPress.**

A standalone, zero-dependency Go binary powered by the exact same 10-view rendering core as the [Foldship](https://github.com/Frank-Loong/Foldship) WordPress plugin. Drop it into GitHub Actions, a cron job, or your local terminal.

[![Release](https://img.shields.io/github/v/release/Frank-Loong/foldship-engine?color=ea3f2b)](https://github.com/Frank-Loong/foldship-engine/releases)
[![Checks](https://img.shields.io/github/actions/workflows/quality.yml/badge.svg?branch=main)](https://github.com/Frank-Loong/foldship-engine/actions/workflows/quality.yml)
[![License](https://img.shields.io/github/license/Frank-Loong/foldship-engine)](LICENSE)

[Download](https://github.com/Frank-Loong/foldship-engine/releases/latest) · [Quick Start](#quick-start) · [Configuration](#configuration) · [Foldship Family](#the-foldship-family) · [简体中文](README-zh_CN.md)

<img src="https://raw.githubusercontent.com/Frank-Loong/Foldship/main/images/demo-views.webp" alt="All 10 Notion database views rendered by Foldship: gallery, board, table, calendar, timeline, chart, and dashboard" width="100%">

</div>

> [!NOTE]
> **Using WordPress on a server that can reach Notion directly?** Install the [Foldship](https://github.com/Frank-Loong/Foldship) WordPress plugin instead — no CLI, no config files, and full native WordPress features out of the box. Reach for `foldship-engine` when publishing to **Hugo, Astro, VitePress, or Ghost**, or when your WordPress server can't reach Notion directly.

## Why foldship-engine?

Most Notion-to-Markdown exporters strip out complex layouts and turn inline databases into broken links or plain lists. `foldship-engine` brings Foldship's full block and database renderer into a single Go binary — no Node.js runtime, no SaaS proxy, no monthly fees:

- **Full block & 10-view parity**: Nested blocks, columns, callouts, tabs, code highlighting, KaTeX math (`mhchem`), Mermaid diagrams, synced blocks, and all 10 Notion database views (table, board, gallery, list, calendar, timeline, chart, map, form link, and dashboard) with your Notion filters, sorts, and groups intact.
- **Permanent local media**: Notion's signed S3 file URLs expire after an hour, so uploaded images and attachments are copied locally into your site. External images keep their original URLs.
- **Working internal links**: Links between synced pages, subpages, and specific blocks resolve to your own site URLs and update automatically if a page moves.
- **Fast incremental sync**: Unchanged pages are skipped on subsequent runs. Pages containing inline databases or synced blocks are refreshed automatically since Notion doesn't report changes inside them.
- **Strict deletion safety**: A page is removed from your site only when Notion explicitly confirms it is in the trash or its properties no longer match your filter. Network outages or revoked permissions never delete published content.

## Quick start

1. In Notion, open [**Developer connections**](https://app.notion.com/developers/connections) and create a connection. Under **Configuration**, grant **Read content** and copy the **API token**. Under **Content access**, select your databases or pages.
2. Download the prebuilt binary for your OS from [Releases](https://github.com/Frank-Loong/foldship-engine/releases/latest), or build from source with Go 1.27+:

   ```bash
   go build -o foldship .
   ```

3. Inside your site directory, generate a starter `foldship.toml` (replace `hugo` with `astro`, `vitepress`, `ghost`, or `wordpress`):

   ```bash
   foldship init hugo
   ```

4. Paste your Notion database (or page) URL into `foldship.toml`, export your token, and sync:

   ```bash
   export NOTION_TOKEN=ntn_your_token
   foldship sync
   ```

Useful flags:
- `foldship sync --dry-run` — preview additions, updates, and removals without writing files
- `foldship sync --full` — rewrite every page from scratch
- `foldship sync --watch 10m` — stay running and sync every 10 minutes

Sync state is stored in `.foldship/state.json`. Keep this file (commit it to Git or persist it in CI cache); without it, every page and file will be re-fetched and deletions made in the meantime won't be detected.

## Property mapping

Common English and Chinese Notion property names are detected automatically. Only a title property is required.

| Field | Default Notion names | Behavior |
| --- | --- | --- |
| `title` | Any title property | Required |
| `status` | `Status`, `状态` | `Published`, `Publish`, `Public`, `Live`, `已发布`, `公开`, `上线`, or a checked checkbox publishes the page; other values are skipped. If absent, all pages publish. |
| `date` | `Date`, `日期` | Defaults to the page's creation date |
| `slug` | `Slug`, `别名` | Generated from the title when empty, and kept stable if the title later changes |
| `description` | `Summary`, `Excerpt`, `Description`, `摘要` | Written to front matter / excerpt |
| `cover` | `Featured Image`, `特色图片` | Falls back to the Notion page cover |
| `categories` | `Categories`, `Category`, `分类` | Mapped to categories (or Ghost tags) |
| `tags` | `Tags`, `Tag`, `标签` | Mapped to tags |
| `password` | `Password`, `密码` | WordPress only (static generators and Ghost cannot enforce per-page passwords) |

Nested subpages are also published recursively beneath their parent page's URL.

## Hugo, Astro, and VitePress

Default output paths per static site generator:

| Target | Content directory | Media directory | Default permalink |
| --- | --- | --- | --- |
| Hugo | `content/posts` | `static/notion` | `/posts/{slug}/` |
| Astro | `src/content/blog` | `public/notion` | `/blog/{slug}/` |
| VitePress | `posts` | `public/notion` | `/posts/{slug}` |

Standard prose, headings, lists, simple tables, code blocks, and images compile to clean Markdown. Richer Notion structures that Markdown can't express (columns, callouts, tabs, and inline database views) emit semantic HTML. Pages that need styling load `foldship.css` and `foldship.js` placed alongside your media directory; KaTeX and Mermaid load on demand from jsDelivr (configurable via `cdn`).

- **Hugo**: Enable raw HTML rendering in `hugo.toml` so rich Notion blocks aren't stripped:

  ```toml
  [markup.goldmark.renderer]
  unsafe = true
  ```

- **Astro**: Default front matter matches Astro's official blog template (`title`, `description`, `pubDate`, `updatedDate`). Extend your content collection schema if you enable `categories`, `tags`, or `[extra]`.
- **Subpath deployments**: If your site lives under a subpath such as `https://example.com/docs/`, set `base = "/docs"`.

Foldship only updates or deletes Markdown files that carry a `notion_id` front-matter field. Hand-written files are never overwritten; if a filename collides, Foldship leaves your file untouched and warns you during sync.

### Running in GitHub Actions

This workflow syncs hourly and commits changes back to your repository, triggering your normal site deployment. Save your Notion API token as the repository secret `NOTION_TOKEN`:

```yaml
name: Notion sync
on:
  schedule: [{ cron: '23 * * * *' }]
  workflow_dispatch:
permissions:
  contents: write
jobs:
  sync:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v6
      - run: |
          curl -fsSL https://github.com/Frank-Loong/foldship-engine/releases/latest/download/foldship-engine-linux-amd64.tar.gz | tar -xz -C "$RUNNER_TEMP"
          "$RUNNER_TEMP/foldship" sync
        env:
          NOTION_TOKEN: ${{ secrets.NOTION_TOKEN }}
      - if: always()
        run: |
          git config user.name "github-actions[bot]"
          git config user.email "41898282+github-actions[bot]@users.noreply.github.com"
          git add --all
          git diff --cached --quiet || (git commit -m "Update from Notion" && git push)
```

> [!NOTE]
> Pushes made with the default `GITHUB_TOKEN` do not trigger downstream `on: push` workflows. If another GitHub Actions workflow builds your site, trigger it with `on: workflow_run`.

## Ghost

In Ghost, go to **Settings → Integrations → Add custom integration** and export the **Admin API key** as `GHOST_ADMIN_KEY`:

```toml
[output]
type = "ghost"
url = "https://example.com"
```

Standard blocks remain editable inside Ghost and richer Notion structures render as HTML cards (subsequent edits in Notion overwrite the post as the single source of truth). Both Notion categories and tags map to Ghost tags, future dates schedule posts, and deleting a page in Notion switches the Ghost post to draft.

## WordPress

Use this mode when your WordPress server cannot reach `api.notion.com` or runs on an underpowered host. It requires the [Foldship](https://github.com/Frank-Loong/Foldship) WordPress plugin **2.15 or later**.

In WordPress, create an application password for an administrator under **Users → Profile → Application Passwords**, export it as `WORDPRESS_PASSWORD`, and configure:

```toml
[output]
type = "wordpress"
url = "https://example.com"
user = "admin"
```

Status rules, post types, custom fields, media storage, and deletion policies remain controlled by your Foldship plugin settings, so `[properties]` and `published` in `foldship.toml` are ignored. Do not connect the same database inside the WordPress plugin itself. Your WordPress server downloads uploaded Notion media files directly from Notion's file host.

## Configuration

Every field except `[[source]]` and `[output].type` is optional. Secrets always live in environment variables — never in `foldship.toml`.

```toml
language = "en"            # UI labels & dates: any of 24 languages (e.g. "zh_CN", "de", "ar")
timezone = "UTC"           # IANA timezone, e.g. "Europe/Berlin"
date_format = "F j, Y"     # PHP date format; defaults to the locale standard
time_format = "H:i"
week_start = "monday"      # first day of the week in calendar views
all_views = false          # render all database views in tabs instead of only the first view
maps = true                # load OpenStreetMap tiles for map views; false renders place lists only
embeds = ["example.com"]   # extra domains allowed in iframes beyond video platforms; ["*"] allows all
cdn = "https://cdn.jsdelivr.net"            # CDN base URL for KaTeX and Mermaid
published = ["Published", "Publish", "Public", "Live", "已发布", "公开", "上线"]

[[source]]
database = "https://www.notion.so/…"        # or page = "…" to publish a page with all subpages
only = { Category = "Blog, News" }          # page must match every listed property (comma = OR)

[output]
type = "hugo"              # hugo, astro, vitepress, ghost, or wordpress
folder = "content/posts"
permalink = "/posts/{slug}/"                # match your site generator's permalink pattern
media = "static/notion"
media_url = "/notion/"
base = ""                  # subpath prefix if not hosted at root, e.g. "/docs"
url = ""                   # Ghost or WordPress site URL
user = ""                  # WordPress administrator username

[properties]               # custom Notion property names; "" disables a field
date = "Publish on"
cover = ""

[front_matter]             # rename output front-matter keys; "" omits a key
cover = "featured_image"   # also supports title, date, updated, description, categories, tags

[extra]                    # additional front-matter fields mapped from Notion properties
author = "Author"
featured = "Featured"
```

## The Foldship family

| Project | Best for | What it does |
| --- | --- | --- |
| [**Foldship**](https://github.com/Frank-Loong/Foldship) | WordPress sites | Primary zero-ops WordPress plugin: install one ZIP for Gutenberg/HTML output, WooCommerce, 5 SEO plugins, Polylang/WPML, and MCP AI publishing. |
| **foldship-engine** *(this repo)* | Hugo, Astro, VitePress, Ghost — or WP servers blocked from Notion | Standalone Go binary with the exact same 10-view renderer. Runs in GitHub Actions, cron, or locally. |
| [**foldship-edge**](https://github.com/Frank-Loong/foldship-edge) | Multi-site WordPress setups, quiet sites, or R2 media | Optional Cloudflare Worker for the WordPress plugin: multi-site webhook fan-out, edit debouncing, 5-minute cron, and Cloudflare R2 media hosting. |

## Known limits

- Notion comments and block types not exposed by the Notion API are not published.
- Sites that rely on WordPress-only oEmbed providers fall back to bookmark cards on static/Ghost outputs.
- Notion rate-limits integrations to ~3 requests/second on average, so an initial sync of several hundred pages takes a few minutes.

## Development

```bash
go vet ./... && go test ./...
```

Golden snapshot tests verify byte-for-byte rendering parity against the [Foldship](https://github.com/Frank-Loong/Foldship) WordPress plugin. To sync updated stylesheets, scripts, and locale strings from a sibling checkout, run `scripts/assets.sh ../Foldship`.

## License

[GPL-3.0](LICENSE) © Frank-Loong.
