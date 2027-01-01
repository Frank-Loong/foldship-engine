package notion

import (
	"net/url"
	"regexp"
	"strings"
)

const idPattern = `(?:[a-f0-9]{32}|[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12})`

var (
	hexID    = regexp.MustCompile(`^[a-f0-9]{32}$`)
	wholeID  = regexp.MustCompile(`(?i)^` + idPattern + `$`)
	pathID   = regexp.MustCompile(`(?i)(?:^|[/-])(` + idPattern + `)/?$`)
	notHost  = regexp.MustCompile(`(?:^|\.)notion\.(?:so|site|com)$`)
	rest     = regexp.MustCompile(`[?#].*$`)
	uploaded = regexp.MustCompile(`(?i)^https://(?:[\w.-]+\.(?:notion-static|notionusercontent)\.com|file\.notion\.(?:so|com)|prod-files-secure\.s3[\w.-]*\.amazonaws\.com|s3[\w.-]*\.amazonaws\.com/secure\.notion-static\.com)/`)
)

// Normalize removes the hyphens of an ID.
func Normalize(id string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(id), "-", ""))
}

// Hyphenate writes an ID in the form that anchors and the API use.
func Hyphenate(id string) string {
	if hex := Normalize(id); hexID.MatchString(hex) {
		return hex[:8] + "-" + hex[8:12] + "-" + hex[12:16] + "-" + hex[16:20] + "-" + hex[20:]
	}
	return strings.TrimSpace(id)
}

// ParseID reads what people paste: an ID with or without hyphens, or a link. It is empty if there is none.
func ParseID(text string) string {
	if match := pathID.FindStringSubmatch(rest.ReplaceAllString(strings.TrimSpace(text), "")); match != nil {
		return Normalize(match[1])
	}
	return ""
}

// ParseLink finds the page and the block that a link within Notion leads to. Both are empty for other links.
func ParseLink(href string) (page, block string) {
	address, err := url.Parse(href)
	// Links inside the workspace come without a host, for example "/1f2e...".
	if err != nil || (address.Host != "" && !notHost.MatchString(strings.ToLower(address.Hostname()))) {
		return "", ""
	}
	if wholeID.MatchString(address.Fragment) {
		block = Normalize(address.Fragment)
	}
	// "?p=" names the row opened on top of a database view.
	if row := address.Query().Get("p"); wholeID.MatchString(row) {
		page = Normalize(row)
	} else if match := pathID.FindStringSubmatch(address.Path); match != nil {
		page = Normalize(match[1])
	}
	return page, block
}

// IsWorkspaceLink tells whether only members of the workspace can open a link. Published pages are on notion.site.
func IsWorkspaceLink(href string) bool {
	page, _ := ParseLink(href)
	address, err := url.Parse(href)
	return page != "" && err == nil && !strings.HasSuffix(strings.ToLower(address.Hostname()), ".notion.site")
}

// IsUploaded tells whether Notion hosts a file, so that its address expires.
func IsUploaded(address string) bool { return uploaded.MatchString(address) }
