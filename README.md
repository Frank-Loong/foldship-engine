# foldship-engine

English | [简体中文](README-zh_CN.md)

Publishes Notion pages as Markdown for **Hugo**, **Astro** and **VitePress**, or to **Ghost** and **WordPress**. One program without dependencies, for a cron job, GitHub Actions or your own computer.

It renders pages like [Foldship](https://github.com/Frank-Loong/Foldship), the WordPress plugin it comes from. If you have WordPress and it can reach Notion, the plugin alone is all you need.

- **All the content**: nested blocks, columns, callouts, code, formulas, Mermaid diagrams, synced blocks, and databases as table, board, gallery, list, calendar, timeline, chart, map, form link and dashboard, with the filters, order and groups of their views.
- **Files that last**: images and attachments uploaded to Notion are copied to your site, because their addresses at Notion expire after an hour. Images of other websites stay there.
- **Links that work**: links between pages, to blocks and to subpages lead to your site, and follow a page to its new address.
- **Only changes**: pages that have not changed are not read again. Pages with an embedded database or a synced block are, because Notion does not report changes in these.
- **Careful with deletions**: a page is removed from the site when Notion says that it is in the trash or its properties no longer match. If Notion cannot be reached, or a page is no longer shared, everything stays.

## Start

1. Create a connection under [**Developer connections**](https://app.notion.com/developers/connections) in Notion. Under **Configuration**, allow it to read content and copy its API token. Under **Content access**, choose your database.
2. Download the program for your system from the [releases](https://github.com/Frank-Loong/foldship-engine/releases), or build it with Go 1.27 or later:

   ```bash
   go build -o foldship .
   ```

3. In the folder of your site, write a configuration. Instead of `hugo`, use `astro`, `vitepress`, `ghost` or `wordpress`.

   ```bash
   foldship init hugo
   ```

4. Paste the link of your database into `foldship.toml`, and run:

   ```bash
   export NOTION_TOKEN=ntn_your_key
   ```

   ```bash
   foldship sync
   ```

`foldship sync --dry-run` shows what would change, `--full` writes every page again, and `--watch 10m` goes on and syncs every ten minutes.

What Foldship knows about the last sync is in `.foldship/state.json`. Keep this file, in Git or in a cache. Without it, every page is read and every file is downloaded again, and pages that were deleted meanwhile stay on the site.

## Properties

These properties are found by their usual names, in English or Chinese. Only the title is required.

| Field         | Names in Notion               |                                                                                                                       |
| ------------- | ----------------------------- | --------------------------------------------------------------------------------------------------------------------- |
| `title`       | the title, whatever its name  |                                                                                                                       |
| `status`      | Status                        | Published, Publish, Public, Live, or a ticked checkbox. Other pages are not published. Without this property, all are |
| `date`        | Date                          | otherwise the day the page was created                                                                                |
| `slug`        | Slug                          | otherwise made from the title, and kept when the title changes                                                        |
| `description` | Summary, Excerpt, Description |                                                                                                                       |
| `cover`       | Featured Image                | otherwise the cover of the page                                                                                       |
| `categories`  | Categories, Category          |                                                                                                                       |
| `tags`        | Tags, Tag                     |                                                                                                                       |
| `password`    | Password                      | pages with a password are only published to WordPress, which can ask for it                                           |

Subpages are published, too, below the address of their parent.

## Hugo, Astro and VitePress

|           | Pages              | Files           | Address          |
| --------- | ------------------ | --------------- | ---------------- |
| Hugo      | `content/posts`    | `static/notion` | `/posts/{slug}/` |
| Astro     | `src/content/blog` | `public/notion` | `/blog/{slug}/`  |
| VitePress | `posts`            | `public/notion` | `/posts/{slug}`  |

Text, headings, lists, tables, code and images become Markdown. What Markdown does not have, such as columns, callouts and databases, becomes HTML. Pages that need it load `foldship.css` and `foldship.js`, which Foldship puts next to the files. KaTeX and Mermaid come from jsDelivr when a page has formulas or diagrams.

- **Hugo** leaves HTML out unless you allow it in `hugo.toml`:

  ```toml
  [markup.goldmark.renderer]
  unsafe = true
  ```

- **Astro**: the entries match the schema of the blog template (`title`, `description`, `pubDate`, `updatedDate`). Add `categories`, `tags` or `[extra]` to your schema if you want to use them.
- If your site is in a folder such as `https://example.com/docs/`, set `base = "/docs"`.

Foldship only changes and removes files that have a `notion_id`. If a file of your own has the same name as a page, it stays, and the sync tells you.

### With GitHub Actions

This syncs every hour and commits the result, which starts the build of your site. Store the key as the secret `NOTION_TOKEN`.

```yaml
name: Notion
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

GitHub does not start other workflows after a push with this key. If one of yours builds the site, let it start with `on: workflow_run`.

## Ghost

In Ghost, open **Settings → Integrations → Add custom integration**, and copy the **Admin API key** into the environment variable `GHOST_ADMIN_KEY`.

```toml
[output]
type = "ghost"
url = "https://example.com"
```

Simple blocks can be edited in Ghost, and the others are HTML cards, but the next change in Notion replaces the post. Categories and tags both become tags. A date in the future schedules a new post. When a page is removed in Notion, its post becomes a draft.

## WordPress

This is for sites that cannot reach Notion, or whose server is too slow to read it. It needs the plugin [Foldship](https://github.com/Frank-Loong/Foldship) 2.15 or later. In WordPress, open **Users → Profile → Application Passwords** of an administrator, create one, and copy it into the environment variable `WORDPRESS_PASSWORD`.

```toml
[output]
type = "wordpress"
url = "https://example.com"
user = "admin"
```

The settings of the plugin decide about statuses, post types, fields, files and deletions, so `[properties]` and `published` have no effect there. The same database must not be connected in the plugin. Your server downloads the files of a page from Notion's file storage itself.

## Settings

Everything except a source and the type of the output can be left out. Keys are never part of this file.

```toml
language = "en"            # labels and dates: one of 24 languages, such as "zh_CN", "de", or "ar"
timezone = "UTC"           # such as "Europe/Berlin"
date_format = "F j, Y"     # as in PHP; the default follows the language
time_format = "H:i"
week_start = "monday"      # in calendars
all_views = false          # show all views of a database in tabs, not only the first one
maps = true                # map views load tiles from OpenStreetMap; otherwise they are lists
embeds = ["example.com"]   # more websites that may be embedded, besides video platforms; ["*"] allows all
cdn = "https://cdn.jsdelivr.net"            # where KaTeX and Mermaid come from
published = ["Published", "Publish", "Public", "Live", "已发布", "公开", "上线"]

[[source]]
database = "https://www.notion.so/…"        # or page = "…", which is published with its subpages
only = { Category = "Blog, News" }          # every property must have one of its values

[output]
type = "hugo"              # astro, vitepress, ghost, wordpress
folder = "content/posts"
permalink = "/posts/{slug}/"                # as in the settings of your generator
media = "static/notion"
media_url = "/notion/"
base = ""                  # the folder of the site, such as "/docs"
url = ""                   # the address of Ghost or WordPress
user = ""                  # WordPress only

[properties]               # other names of your properties; "" turns a field off
date = "Publish on"
cover = ""

[front_matter]             # other names of the entries; "" leaves one out
cover = "featured_image"   # also title, date, updated, description, categories, tags

[extra]                    # more entries, each from a property
author = "Author"
featured = "Featured"
```

## Limits

- Comments, and blocks that the API of Notion does not deliver, are not published.
- Websites that only WordPress can embed appear as a card with a link.
- Notion allows three requests per second. A first sync of some hundred pages takes a few minutes.

## Development

```bash
go vet ./... && go test ./...
```

The tests compare every kind of content with what the plugin makes of it. To take over its stylesheets, scripts and texts, run `scripts/assets.sh ../Foldship`.

[GPL-3.0](LICENSE)
