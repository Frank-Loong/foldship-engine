<div align="center">

<img src="https://raw.githubusercontent.com/Frank-Loong/Foldship/main/assets/icon.svg" width="84" height="84" alt="Foldship">

# foldship-engine

**在 Notion 写作，发布到 Hugo、Astro、VitePress、Ghost 或 WordPress。**

单一零依赖 Go 二进制程序，内置与 [Foldship](https://github.com/Frank-Loong/Foldship) WordPress 插件完全一致的 10 种数据库视图与全区块渲染内核。放进 GitHub Actions、定时任务或本地终端即可运行。

[![Release](https://img.shields.io/github/v/release/Frank-Loong/foldship-engine?color=ea3f2b)](https://github.com/Frank-Loong/foldship-engine/releases)
[![Checks](https://img.shields.io/github/actions/workflows/quality.yml/badge.svg?branch=main)](https://github.com/Frank-Loong/foldship-engine/actions/workflows/quality.yml)
[![License](https://img.shields.io/github/license/Frank-Loong/foldship-engine)](LICENSE)

[下载程序](https://github.com/Frank-Loong/foldship-engine/releases/latest) · [快速开始](#快速开始) · [配置说明](#配置说明) · [Foldship 全家桶](#foldship-全家桶) · [English](README.md)

<img src="https://raw.githubusercontent.com/Frank-Loong/Foldship/main/images/demo-views-zh_CN.webp" alt="Foldship 渲染的全部 10 种 Notion 数据库视图：画廊、看板、表格、日历、时间线、图表与仪表盘" width="100%">

</div>

> [!NOTE]
> **如果你用的是 WordPress 且服务器可以直连 Notion**：直接安装主力插件 [Foldship](https://github.com/Frank-Loong/Foldship) 即可，上传 ZIP 零配置上手，功能最全。当你使用 **Hugo、Astro、VitePress、Ghost**，或 WordPress 源站网络无法直连 Notion 时，选 `foldship-engine`。

## 为什么选 foldship-engine？

大多数 Notion 导出工具遇到复杂排版就变形，内嵌数据库更是直接变成失效链接或纯文本列表。`foldship-engine` 把 Foldship 的完整渲染引擎封装成单一 Go 可执行文件——无需 Node.js 环境、不经过任何第三方中转，也没有付费墙：

- **与主插件一致的 10 种视图还原度**：嵌套区块、分栏、标注、标签页、代码高亮、KaTeX 公式（含 `mhchem` 化学式）、Mermaid 图表、同步块，以及全部 10 种数据库视图（表格、看板、画廊、列表、日历、时间线、图表、地图、表单链接、仪表盘），原样保留 Notion 的筛选、排序与分组。
- **图片持久化不失效**：Notion 上传文件的签名链接一小时后即过期，`foldship-engine` 会把上传的图片和附件自动下载到你的站点目录；外链图片保持原地址。
- **站内互链与锚点不失灵**：页面互链、子页面链接以及指向单个区块的锚点都会重写为本站链接，页面改名或移动后自动跟随更新。
- **增量同步，省时省请求**：未改动的页面直接跳过；含内嵌数据库或同步块的页面会自动刷新（因为 Notion 不会在这些内容变化时更新宿主页面的编辑时间）。
- **严格删除保护**：只有 Notion 明确确认页面已进入回收站，或属性不再满足筛选条件时，才会从站点移除。断网、限流或权限撤销绝不误删线上文章。

## 快速开始

1. 在 Notion 的[**开发者连接**](https://app.notion.com/developers/connections)里新建连接，在「**配置**」中勾选**读取内容**并复制 **API 令牌**，再到「**内容访问权限**」中勾选目标数据库或页面。
2. 从 [Releases](https://github.com/Frank-Loong/foldship-engine/releases/latest) 下载对应系统的预编译程序，或使用 Go 1.27+ 自行编译：

   ```bash
   go build -o foldship .
   ```

3. 在站点根目录生成默认配置 `foldship.toml`（`hugo` 可替换为 `astro`、`vitepress`、`ghost` 或 `wordpress`）：

   ```bash
   foldship init hugo
   ```

4. 把 Notion 数据库（或页面）链接填入 `foldship.toml`，设置令牌并运行同步：

   ```bash
   export NOTION_TOKEN=ntn_你的令牌
   foldship sync
   ```

常用参数：
- `foldship sync --dry-run`：预览即将新增、更新和移除的页面，不写入任何文件
- `foldship sync --full`：全量重新写入所有页面
- `foldship sync --watch 10m`：常驻后台，每 10 分钟增量同步一次

同步状态保存在 `.foldship/state.json`，请妥善保留该文件（提交到 Git 或放入 CI 缓存均可）。丢失状态文件会导致所有页面与媒体重新拉取，且期间在 Notion 删除的页面无法自动清理。

## 属性映射

常见中英文属性名会自动识别，仅标题属性是必需的。

| 字段 | 默认 Notion 属性名 | 说明 |
| --- | --- | --- |
| `title` | 任意标题属性 | 必需 |
| `status` | `状态`、`Status` | `已发布`、`公开`、`上线`、`Published`、`Publish`、`Public`、`Live` 或已勾选的复选框会发布，其余跳过；无此属性时全部发布 |
| `date` | `日期`、`Date` | 留空时默认取页面创建时间 |
| `slug` | `别名`、`Slug` | 留空时按标题自动生成，后续修改标题也不会改变已生成的别名 |
| `description` | `摘要`、`Summary`、`Excerpt`、`Description` | 写入 Front Matter / 摘要 |
| `cover` | `特色图片`、`Featured Image` | 留空时回退为页面封面 |
| `categories` | `分类`、`Categories`、`Category` | 写入分类（Ghost 中转为标签） |
| `tags` | `标签`、`Tags`、`Tag` | 写入标签 |
| `password` | `密码`、`Password` | 仅对 WordPress 生效（静态站与 Ghost 不支持单页访问密码） |

子页面会递归同步发布，路径自动挂在父页面下方。

## Hugo、Astro 与 VitePress

各静态站点生成器的默认输出目录：

| 目标框架 | 文章目录 | 媒体目录 | 默认固定链接 |
| --- | --- | --- | --- |
| Hugo | `content/posts` | `static/notion` | `/posts/{slug}/` |
| Astro | `src/content/blog` | `public/notion` | `/blog/{slug}/` |
| VitePress | `posts` | `public/notion` | `/posts/{slug}` |

段落、标题、列表、简单表格、代码块和图片会生成干净的 Markdown；分栏、标注、标签页、内嵌数据库等 Markdown 无法表达的内容则输出为语义化 HTML。包含这些富内容的页面会自动引入 `foldship.css` 和 `foldship.js`（随媒体文件一起输出）；公式与图表按需从 jsDelivr 加载 KaTeX 和 Mermaid（可通过 `cdn` 自定义）。

- **Hugo**：默认会过滤 Markdown 中的原始 HTML，请在 `hugo.toml` 中放行：

  ```toml
  [markup.goldmark.renderer]
  unsafe = true
  ```

- **Astro**：默认 Front Matter 对齐官方博客模板（`title`、`description`、`pubDate`、`updatedDate`）；如需启用 `categories`、`tags` 或 `[extra]`，请在你的 collection schema 中补充对应字段。
- **子目录部署**：如果站点部署在子路径（例如 `https://example.com/docs/`），请设置 `base = "/docs"`。

Foldship 只会修改或删除 Front Matter 中带有 `notion_id` 的文件。你手写的文章绝不会被覆盖；遇到同名文件时，Foldship 会保留原文件并在同步输出中提示冲突。

### 搭配 GitHub Actions 自动同步

以下工作流每小时同步一次并自动提交变更，随后触发站点正常构建。请先在仓库 Secrets 中保存 `NOTION_TOKEN`：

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
> 默认 `GITHUB_TOKEN` 推送的提交不会触发其他 `on: push` 工作流。如果你的站点由另一个工作流负责构建部署，请改用 `on: workflow_run` 触发。

## Ghost

在 Ghost 后台打开 **Settings → Integrations → Add custom integration**，将 **Admin API key** 导出为环境变量 `GHOST_ADMIN_KEY`：

```toml
[output]
type = "ghost"
url = "https://example.com"
```

基础内容块支持在 Ghost 编辑器里查看，复杂 Notion 区块则转为 HTML 卡片（Notion 依然是唯一内容源，后续改动会覆盖文章）。分类与标签统一映射为 Ghost 标签；未来日期的新文章会自动设为定时发布；在 Notion 中移除的页面会转为 Ghost 草稿。

## WordPress

适用于 WordPress 源站无法直连 `api.notion.com`，或主机性能偏弱的场景。需要目标站点安装 [Foldship](https://github.com/Frank-Loong/Foldship) 插件 **2.15 及以上版本**。

在 WordPress 后台「**用户 → 个人资料 → 应用程序密码**」为管理员创建一个应用程序密码并导出为 `WORDPRESS_PASSWORD`，再配置：

```toml
[output]
type = "wordpress"
url = "https://example.com"
user = "admin"
```

发布状态、文章类型、自定义字段、媒体存储与删除策略均由 WordPress 端的 Foldship 插件配置接管，`foldship.toml` 中的 `[properties]` 和 `published` 不生效。请勿在插件里重复连接同一个数据库。页面中的上传文件由你的 WordPress 服务器自行从 Notion 文件域名拉取入库。

## 配置说明

除 `[[source]]` 和 `[output].type` 外，其余配置均可省略。所有密钥都通过环境变量注入，切勿写入 `foldship.toml`。

```toml
language = "zh_CN"         # 标签与日期语言，内置 24 种（如 "en"、"ja"、"de"）
timezone = "Asia/Shanghai" # IANA 时区
date_format = "Y年n月j日"  # PHP 日期格式，默认跟随语言
time_format = "H:i"
week_start = "monday"      # 日历视图的每周起始日
all_views = false          # 是否以标签页展示全部视图（默认仅第一个视图）
maps = true                # 地图视图加载 OpenStreetMap 瓦片；关闭后仅显示地点列表
embeds = ["example.com"]   # 除视频平台外额外允许 iframe 嵌入的域名；["*"] 表示全部允许
cdn = "https://cdn.jsdelivr.net"            # KaTeX 与 Mermaid 的 CDN 地址
published = ["已发布", "公开", "上线", "Published", "Publish", "Public", "Live"]

[[source]]
database = "https://www.notion.so/…"        # 或改用 page = "…" 连同全部子页面发布
only = { "分类" = "博客, 新闻" }            # 需同时满足所有属性条件（英文逗号表示“或”）

[output]
type = "hugo"              # hugo、astro、vitepress、ghost 或 wordpress
folder = "content/posts"
permalink = "/posts/{slug}/"                # 与目标站点生成器的链接规则保持一致
media = "static/notion"
media_url = "/notion/"
base = ""                  # 非根目录部署时的路径前缀，如 "/docs"
url = ""                   # Ghost 或 WordPress 站点地址
user = ""                  # 仅 WordPress：管理员用户名

[properties]               # 覆盖默认 Notion 属性名；设为 "" 关闭该字段
date = "发布时间"
cover = ""

[front_matter]             # 重命名输出 Front Matter 字段名；设为 "" 省略该字段
cover = "featured_image"   # 支持 title、date、updated、description、categories、tags

[extra]                    # 将额外 Notion 属性写入 Front Matter
author = "作者"
featured = "推荐"
```

## Foldship 全家桶

| 项目 | 适用场景 | 解决什么问题 |
| --- | --- | --- |
| [**Foldship**](https://github.com/Frank-Loong/Foldship) | WordPress 站点 | 零运维主力插件：上传一个 ZIP 即享 Gutenberg/HTML、WooCommerce、5 大 SEO、Polylang/WPML 与 MCP AI 发布。 |
| **foldship-engine**（本仓库） | Hugo、Astro、VitePress、Ghost，或连不上 Notion 的 WP 服务器 | 零依赖单一 Go 二进制，复用同款 10 视图渲染内核，支持 GitHub Actions、Cron 或本地运行。 |
| [**foldship-edge**](https://github.com/Frank-Loong/foldship-edge) | 多站 WordPress 共用连接、低流量站点或 R2 图床 | WordPress 插件的可选 Cloudflare Worker 伴侣：多站 Webhook 分发、编辑防抖、每 5 分钟 Cron 与 Cloudflare R2 图床托管。 |

## 已知限制

- Notion 评论及 Notion API 未暴露的区块类型无法同步。
- 仅 WordPress 原生支持的 oEmbed 站点在静态站和 Ghost 中会降级为书签卡片。
- Notion API 平均限流约 3 次请求/秒，几百篇页面的首次全量同步通常需要几分钟。

## 本地开发

```bash
go vet ./... && go test ./...
```

内置快照测试会与 [Foldship](https://github.com/Frank-Loong/Foldship) WordPress 插件的输出逐字节比对。如需从同级目录的插件仓同步最新样式、脚本与多语言文案，运行 `scripts/assets.sh ../Foldship`。

## 许可证

[GPL-3.0](LICENSE) © Frank-Loong.
