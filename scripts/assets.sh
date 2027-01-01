#!/usr/bin/env bash
# Takes the stylesheets, scripts and texts of pages from the WordPress plugin, after its "npm run build":
#
#   scripts/assets.sh ../Foldship
set -euo pipefail
cd "$(dirname "$0")/.."
from="$1/assets/dist"
to=internal/render/assets

cat "$from/css/frontend.css" "$from/css/database.css" > "$to/foldship.css"
# WordPress has this rule itself.
echo '.wp-block-image{margin:1.25em 0}.wp-block-image img{max-width:100%;height:auto}' >> "$to/foldship.css"
cp "$from/js/content.js" "$from/js/code.js" "$to/"
cp "$from/js/katex-mermaid.js" "$to/math.js"
node scripts/texts.js "$1"
