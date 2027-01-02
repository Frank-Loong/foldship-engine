# foldship-engine

[English](README.md) | 简体中文

把 Notion 页面发布成 **Hugo**、**Astro**、**VitePress** 用的 Markdown，也可以直接发布到 **Ghost** 和 **WordPress**。只有一个程序，没有其他依赖，放进定时任务、GitHub Actions 或者在自己电脑上运行都行。

它的显示效果与 WordPress 插件 [Foldship](https://github.com/Frank-Loong/Foldship) 一致，也是从那里发展来的。如果你用 WordPress，服务器又能连上 Notion，只装插件就够了。

- **内容完整**：嵌套内容块、分栏、标注、代码、公式、Mermaid 图表、同步块都支持。数据库可以显示为表格、看板、画廊、列表、日历、时间线、图表、地图、表单链接和仪表盘，并沿用视图里的筛选、排序和分组。
- **文件不会失效**：上传到 Notion 的图片和附件会复制到你的网站，因为它们在 Notion 的地址一小时后就过期。其他网站的图片保持原地址。
- **链接可用**：页面之间、指向某个内容块和子页面的链接，都会指向你的网站；页面换了地址，链接也跟着换。
- **只处理变化**：没改过的页面不会重新读取。含有数据库或同步块的页面除外，因为 Notion 不会告诉我们这些内容变了。
- **删除很谨慎**：只有 Notion 确认页面在回收站，或者属性不再符合条件，才会从网站移除。连不上 Notion，或者页面不再授权给连接时，一切保持原样。

## 开始

1. 在 Notion 的[**开发者连接**](https://app.notion.com/developers/connections)里新建一个连接。在「**配置**」里允许它读取内容并复制 API 令牌，再到「**内容访问权限**」里选中你的数据库。
2. 从 [Releases](https://github.com/Frank-Loong/foldship-engine/releases) 下载对应系统的程序，或者用 Go 1.27 以上版本自己编译：

   ```bash
   go build -o foldship .
   ```

3. 在网站的目录里生成配置。`hugo` 可以换成 `astro`、`vitepress`、`ghost` 或 `wordpress`。

   ```bash
   foldship init hugo
   ```

4. 把数据库链接粘贴到 `foldship.toml`，然后运行：

   ```bash
   export NOTION_TOKEN=ntn_你的密钥
   ```

   ```bash
   foldship sync
   ```

`foldship sync --dry-run` 只列出会有什么变化，`--full` 重新写入所有页面，`--watch 10m` 会一直运行，每十分钟同步一次。

上次同步的记录在 `.foldship/state.json`。请保留这个文件，提交到 Git 或放进缓存都可以。没有它，所有页面和文件都要重新读取，期间在 Notion 删除的页面也会留在网站上。

## 属性

下面这些属性按常用的中英文名称自动识别，只有标题是必需的。

| 字段          | Notion 中的名称            |                                                                                              |
| ------------- | -------------------------- | -------------------------------------------------------------------------------------------- |
| `title`       | 标题属性，叫什么都行       |                                                                                              |
| `status`      | 状态、Status               | 已发布、公开、上线、Published 等，或者勾选的复选框；其他页面不发布。没有这个属性时，全部发布 |
| `date`        | 日期、Date                 | 没有时用页面的创建日期                                                                       |
| `slug`        | 别名、Slug                 | 没有时由标题生成，以后改标题也不变                                                           |
| `description` | 摘要、Summary、Description |                                                                                              |
| `cover`       | 特色图片、Featured Image   | 没有时用页面封面                                                                             |
| `categories`  | 分类、Categories           |                                                                                              |
| `tags`        | 标签、Tags                 |                                                                                              |
| `password`    | 密码、Password             | 有密码的页面只会发布到 WordPress，因为只有它能询问密码                                       |

子页面也会发布，地址在上级页面之下。

## Hugo、Astro 和 VitePress

|           | 页面               | 文件            | 地址             |
| --------- | ------------------ | --------------- | ---------------- |
| Hugo      | `content/posts`    | `static/notion` | `/posts/{slug}/` |
| Astro     | `src/content/blog` | `public/notion` | `/blog/{slug}/`  |
| VitePress | `posts`            | `public/notion` | `/posts/{slug}`  |

文字、标题、列表、表格、代码和图片写成 Markdown。Markdown 没有的内容，例如分栏、标注和数据库，写成 HTML。用到它们的页面会加载 `foldship.css` 和 `foldship.js`，这两个文件和图片放在一起。有公式或图表时，KaTeX 和 Mermaid 从 jsDelivr 加载。

- **Hugo** 默认会去掉 HTML，需要在 `hugo.toml` 里允许：

  ```toml
  [markup.goldmark.renderer]
  unsafe = true
  ```

- **Astro**：生成的字段符合官方博客模板（`title`、`description`、`pubDate`、`updatedDate`）。想用 `categories`、`tags` 或 `[extra]`，请加到你的 schema 里。
- 网站在子目录下时，例如 `https://example.com/docs/`，请设置 `base = "/docs"`。

Foldship 只会修改和删除带有 `notion_id` 的文件。你自己的文件与某个页面重名时，文件会保留，同步时会提醒你。

### 配合 GitHub Actions

下面的工作流每小时同步一次并提交结果，随后网站照常构建。密钥存成名为 `NOTION_TOKEN` 的 Secret。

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

这样推送的提交不会触发其他工作流。如果网站由另一个工作流构建，请用 `on: workflow_run` 启动它。

## Ghost

在 Ghost 打开 **Settings → Integrations → Add custom integration**，把 **Admin API key** 放进环境变量 `GHOST_ADMIN_KEY`。

```toml
[output]
type = "ghost"
url = "https://example.com"
```

简单的内容块可以在 Ghost 里编辑，其他的是 HTML 卡片；不过 Notion 里一有修改，文章就会被覆盖。分类和标签都变成 Ghost 的标签。日期在将来的新文章会定时发布。Notion 里移除的页面，文章会改为草稿。

## WordPress

适合连不上 Notion，或者服务器太慢的网站。需要插件 [Foldship](https://github.com/Frank-Loong/Foldship) 2.15 以上版本。在 WordPress 打开管理员的**用户 → 个人资料 → 应用程序密码**，新建一个，放进环境变量 `WORDPRESS_PASSWORD`。

```toml
[output]
type = "wordpress"
url = "https://example.com"
user = "admin"
```

状态、文章类型、字段、文件和删除方式都由插件的设置决定，这里的 `[properties]` 和 `published` 不起作用。同一个数据库不要再在插件里连接。页面里的文件由你的服务器自己从 Notion 的文件存储下载。

## 设置

除了来源和输出类型，其他都可以省略。密钥不写在这个文件里。

```toml
language = "zh_CN"         # 标签和日期的语言，共 24 种，例如 "en"、"ja"、"de"
timezone = "Asia/Shanghai"
date_format = "Y年n月j日"  # 写法与 PHP 相同，默认随语言
time_format = "H:i"
week_start = "monday"      # 日历从星期几开始
all_views = false          # 用标签页显示数据库的全部视图，而不是只显示第一个
maps = true                # 地图视图从 OpenStreetMap 加载地图；关闭后显示为列表
embeds = ["example.com"]   # 除视频网站外，还允许嵌入哪些网站；["*"] 表示全部
cdn = "https://cdn.jsdelivr.net"            # KaTeX 和 Mermaid 从哪里加载
published = ["已发布", "公开", "上线", "Published", "Publish", "Public", "Live"]

[[source]]
database = "https://www.notion.so/…"        # 或 page = "…"，连同子页面一起发布
only = { "分类" = "博客, 新闻" }            # 每个属性都要是其中一个值

[output]
type = "hugo"              # astro、vitepress、ghost、wordpress
folder = "content/posts"
permalink = "/posts/{slug}/"                # 与网站生成器的设置一致
media = "static/notion"
media_url = "/notion/"
base = ""                  # 网站所在的子目录，例如 "/docs"
url = ""                   # Ghost 或 WordPress 的地址
user = ""                  # 仅 WordPress

[properties]               # 属性用了别的名字时填写；"" 表示不用这个字段
date = "发布时间"
cover = ""

[front_matter]             # 更改字段名；"" 表示不写
cover = "featured_image"   # 还有 title、date、updated、description、categories、tags

[extra]                    # 更多字段，各来自一个属性
author = "作者"
featured = "推荐"
```

## 限制

- 评论，以及 Notion API 不提供的内容块，不会发布。
- 只有 WordPress 能嵌入的网站，显示为带链接的卡片。
- Notion 每秒只接受三次请求，几百个页面的首次同步需要几分钟。

## 开发

```bash
go vet ./... && go test ./...
```

测试会把各种内容与插件的输出逐字比较。要更新从插件取来的样式、脚本和文字，运行 `scripts/assets.sh ../Foldship`。

[GPL-3.0](LICENSE)
