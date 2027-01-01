package config

import (
	"fmt"
	"slices"
	"strings"
)

const sourceTemplate = `# A database, or a page with its subpages: paste its link. Share it with your
# integration in Notion: ··· → Connections. More sources need their own [[source]].
[[source]]
database = ""
# page = ""
# only = { Category = "Blog, News" }   # publish only pages with one of these values

`

const settingsTemplate = `
# Language of labels and dates, and the timezone of dates with a time.
language = "en"
timezone = "UTC"

`

// Template is a configuration to start with.
func Template(kind string) (string, error) {
	if !slices.Contains(Types, kind) {
		return "", fmt.Errorf("foldship writes for %s, not for %q", strings.Join(Types, ", "), kind)
	}
	text := "# All settings: https://github.com/Frank-Loong/foldship-engine#settings\n" + settingsTemplate + sourceTemplate + "[output]\ntype = \"" + kind + "\"\n"
	if usual := defaults[kind]; usual.Folder != "" {
		return text + fmt.Sprintf("folder = %q\npermalink = %q\nmedia = %q\n", usual.Folder, usual.Permalink, usual.Media), nil
	}
	text += "url = \"https://example.com\"\n"
	if kind == "ghost" {
		return text + "# The Admin API key is read from GHOST_ADMIN_KEY.\n", nil
	}
	return text + "user = \"admin\"\n# The application password of this user is read from WORDPRESS_PASSWORD.\n", nil
}
