package render

import (
	"math"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/Frank-Loong/foldship-engine/internal/value"
)

var escaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#039;")

// escape makes a text safe, both in HTML and in the quotes of an attribute.
func escape(text string) string { return escaper.Replace(text) }

var (
	badCharacters = regexp.MustCompile(`(?i)[^a-z0-9\-~+_.?#=!&;,/:%@$|*'()\[\]\x{80}-\x{10FFFF}]`)
	scheme        = regexp.MustCompile(`^([a-zA-Z][a-zA-Z0-9+.-]*):`)
	host          = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*://[^/?#]*`)
	schemes       = map[string]bool{"http": true, "https": true, "mailto": true, "tel": true, "sms": true, "ftp": true, "ftps": true, "irc": true, "ircs": true, "webcal": true, "xmpp": true, "feed": true, "news": true}
)

// escapeURL prepares an address for an attribute. It is empty for scripts and other addresses that do not belong on a page.
func escapeURL(address string) string {
	address = badCharacters.ReplaceAllString(strings.ReplaceAll(strings.TrimLeft(address, " \t\r\n"), " ", "%20"), "")
	if address == "" {
		return ""
	}
	if !strings.Contains(address, ":") && !strings.Contains("/#?", address[:1]) {
		address = "http://" + address
	}
	if match := scheme.FindStringSubmatch(address); match != nil && !schemes[strings.ToLower(match[1])] {
		return ""
	}
	front := host.FindString(address)
	address = front + strings.NewReplacer("[", "%5B", "]", "%5D").Replace(address[len(front):])
	return strings.NewReplacer("&", "&#038;", "'", "&#039;").Replace(address)
}

func parseURL(address string) *url.URL {
	parsed, err := url.Parse(address)
	if err != nil {
		return &url.URL{}
	}
	return parsed
}

func hostname(address string) string { return strings.ToLower(parseURL(address).Hostname()) }

// baseName gives the name of the file that an address leads to.
func baseName(address string) string {
	name := path.Base(parseURL(address).Path)
	if name == "/" || name == "." {
		return ""
	}
	return name
}

func extension(address string) string {
	return strings.ToLower(strings.TrimPrefix(path.Ext(parseURL(address).Path), "."))
}

// kinds of files by extension.
var kinds = func() map[string]string {
	all := map[string]string{}
	for kind, extensions := range map[string]string{
		"image": "jpg jpeg jpe gif png bmp tif tiff webp avif ico heic heics heif heifs",
		"video": "3g2 3gp 3gpp 3gp2 asf asx avi divx flv m4v mkv mov mp4 mpe mpeg mpg ogv qt webm wm wmv wmx",
		"audio": "aac ac3 aif aiff flac m3a m4a m4b mka mp1 mp2 mp3 oga ogg ram wav wma",
		"pdf":   "pdf",
		"html":  "html htm",
	} {
		for _, name := range strings.Fields(extensions) {
			all[name] = kind
		}
	}
	return all
}()

// round rounds half away from zero, after removing the noise of binary fractions.
func round(number float64, places int) float64 {
	power := math.Pow(10, float64(places))
	scaled, _ := strconv.ParseFloat(strconv.FormatFloat(number*power, 'g', 15, 64), 64)
	return math.Round(scaled) / power
}

func rounded(number float64, places int) string { return value.Number(round(number, places)) }

func join(parts []string, separator string) string {
	var filled []string
	for _, part := range parts {
		if part != "" {
			filled = append(filled, part)
		}
	}
	return strings.Join(filled, separator)
}

func unique(items []string) []string {
	var result []string
	seen := map[string]bool{}
	for _, item := range items {
		if !seen[item] {
			seen[item] = true
			result = append(result, item)
		}
	}
	return result
}
