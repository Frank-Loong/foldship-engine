package render

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/Frank-Loong/foldship-engine/internal/notion"
	"github.com/Frank-Loong/foldship-engine/internal/value"
)

// What stands before an amount of money, by Notion's name for the currency.
var currencies = map[string]string{
	"dollar": "$", "australian_dollar": "A$", "canadian_dollar": "CA$", "singapore_dollar": "S$", "hong_kong_dollar": "HK$",
	"new_zealand_dollar": "NZ$", "new_taiwan_dollar": "NT$", "euro": "€", "pound": "£", "yen": "¥", "yuan": "¥", "ruble": "₽",
	"rupee": "₹", "won": "₩", "real": "R$", "lira": "₺", "rupiah": "Rp ", "franc": "CHF ", "krona": "SEK ",
	"norwegian_krone": "NOK ", "danish_krone": "DKK ", "mexican_peso": "MX$", "rand": "R ", "zloty": "zł ", "baht": "฿",
	"forint": "HUF ", "koruna": "Kč ", "shekel": "₪", "chilean_peso": "CLP ", "philippine_peso": "₱", "dirham": "AED ",
	"colombian_peso": "COP ", "riyal": "SAR ", "ringgit": "RM ", "leu": "RON ", "argentine_peso": "ARS ", "uruguayan_peso": "UYU ",
	"peruvian_sol": "S/ ", "vietnamese_dong": "₫", "pakistani_rupee": "PKR ", "nigerian_naira": "₦", "bitcoin": "₿",
}

// Formats of the dates in a view; other ones appear as 2026-01-31.
var viewDates = map[string]string{"month_day_year": "m/d/Y", "day_month_year": "d/m/Y", "year_month_day": "Y/m/d"}

// PlainText reads the text of a list of rich text.
func PlainText(richText value.Value) string {
	var out strings.Builder
	for _, part := range richText.List() {
		out.WriteString(part.Get("plain_text").Or(part.Get("text", "content").String()))
	}
	return out.String()
}

// IsAvailable tells whether Notion could provide a value. It gives up on formulas and rollups that depend on too many pages.
func IsAvailable(property value.Value) bool {
	result := property.Get("formula")
	if !result.IsSet() {
		result = property.Get("rollup")
	}
	for _, item := range result.Get("array").List() {
		if !IsAvailable(item) {
			return false
		}
	}
	return result.Get("type").String() != "unsupported"
}

func raw(property value.Value) (kind string, content value.Value) {
	kind = property.Get("type").String()
	if kind == "" {
		for _, key := range property.Keys() {
			if key != "id" {
				kind = key
				break
			}
		}
	}
	return kind, property.Get(kind)
}

// PropertyText reads any property as plain text.
func (r *Renderer) PropertyText(property value.Value) string {
	kind, content := raw(property)
	if !content.IsSet() {
		return ""
	}
	each := func(list value.Value, read func(value.Value) string) string {
		var texts []string
		for _, item := range list.List() {
			texts = append(texts, read(item))
		}
		return join(texts, ", ")
	}
	name := func(item value.Value) string { return item.Get("name").String() }
	switch kind {
	case "title", "rich_text":
		return PlainText(content)
	case "select", "status":
		return name(content)
	case "multi_select", "files":
		return each(content, name)
	case "checkbox", "boolean":
		if content.Bool() {
			return "✓"
		}
	case "date", "created_time", "last_edited_time":
		return r.dateRange(content, value.Value{})
	case "people":
		return each(content, personName)
	case "created_by", "last_edited_by":
		return personName(content)
	case "relation":
		return each(content, func(item value.Value) string {
			title, _ := r.site.Page(notion.Normalize(item.Get("id").String()))
			return title
		})
	case "unique_id":
		prefix := ""
		if content.Get("prefix").Bool() {
			prefix = content.Get("prefix").String() + "-"
		}
		return prefix + content.Get("number").String()
	case "place":
		return content.Get("name").Or(content.Get("address").String())
	case "verification":
		if content.Get("state").String() == "verified" {
			return "✓"
		}
	case "formula":
		return r.PropertyText(content)
	case "rollup":
		if content.Get("type").String() == "array" {
			return each(content.Get("array"), r.PropertyText)
		}
		return r.PropertyText(content)
	case "string", "number", "url", "email", "phone_number":
		return content.String()
	}
	return ""
}

func personName(user value.Value) string {
	if name := strings.TrimSpace(user.Get("name").String()); name != "" {
		return name
	}
	return strings.TrimSpace(user.Get("person", "email").String())
}

var (
	website  = regexp.MustCompile(`^https?://(www\.)?`)
	notPhone = regexp.MustCompile(`[^0-9+]`)
)

// propertyHTML shows a property. schema describes it, and display has the settings of the view.
func (r *Renderer) propertyHTML(property, schema, display value.Value) string {
	kind := property.Get("type").String()
	content := property.Get(kind)
	if !content.IsSet() || (content.IsList() && len(content.List()) == 0) {
		return ""
	}
	each := func(read func(value.Value) string) []string {
		var parts []string
		for _, item := range content.List() {
			parts = append(parts, read(item))
		}
		return parts
	}
	switch kind {
	case "title", "rich_text":
		return r.richText(content)
	case "status":
		if display.Get("status_show_as").String() == "checkbox" {
			// The last group is "Complete".
			groups := schema.Get("status", "groups").List()
			isDone := false
			if len(groups) > 0 {
				for _, id := range groups[len(groups)-1].Get("option_ids").List() {
					isDone = isDone || id.String() == content.Get("id").String()
				}
			}
			return r.checkbox(isDone)
		}
		return tag(content, "notion-tag notion-tag-status")
	case "select":
		return tag(content, "notion-tag notion-tag-select")
	case "multi_select":
		return strings.Join(each(func(option value.Value) string { return tag(option, "notion-tag notion-tag-multi") }), " ")
	case "checkbox":
		return r.checkbox(content.Bool())
	case "number":
		return escape(formatNumber(content.Float(), schema.Get("number", "format").String()))
	case "date", "created_time", "last_edited_time":
		dates := escape(r.dateRange(content, display))
		if dates == "" {
			return ""
		}
		return `<span class="notion-date">` + strings.ReplaceAll(dates, " → ", `</span> <span class="notion-date">→ `) + `</span>`
	case "place":
		label := escape(r.PropertyText(property))
		if !content.Get("lat").IsSet() || !content.Get("lon").IsSet() {
			return label
		}
		latitude, longitude := value.Number(content.Get("lat").Float()), value.Number(content.Get("lon").Float())
		address := fmt.Sprintf("https://www.openstreetmap.org/?mlat=%[1]s&mlon=%[2]s#map=15/%[1]s/%[2]s", latitude, longitude)
		return outside(address, label)
	case "rollup":
		if content.Get("type").String() != "array" {
			return escape(r.PropertyText(property))
		}
		var parts []string
		for _, item := range content.Get("array").List() {
			parts = append(parts, r.propertyHTML(item, value.Value{}, value.Value{}))
		}
		return join(unique(parts), " ")
	case "url":
		label := []rune(website.ReplaceAllString(strings.TrimRight(content.String(), "/"), ""))
		if len(label) > 48 {
			label = append(label[:47:47], '…')
		}
		return outside(content.String(), escape(string(label)))
	case "email":
		return `<a href="` + escapeURL("mailto:"+content.String()) + `">` + escape(content.String()) + `</a>`
	case "phone_number":
		return `<a href="` + escapeURL("tel:"+notPhone.ReplaceAllString(content.String(), "")) + `">` + escape(content.String()) + `</a>`
	case "files":
		return strings.Join(each(r.attachment), " ")
	case "relation":
		return join(each(func(item value.Value) string {
			id := notion.Normalize(item.Get("id").String())
			title, _ := r.site.Page(id)
			if title == "" {
				return ""
			}
			return `<a href="` + escapeURL(r.resolve("https://www.notion.so/"+id)) + `">` + escape(title) + `</a>`
		}), ", ")
	}
	return escape(r.PropertyText(property))
}

// outside is a link that opens in a new tab. label is HTML.
func outside(address, label string) string {
	return `<a href="` + escapeURL(address) + `" target="_blank" rel="noopener noreferrer">` + label + `</a>`
}

// sortValue stands for a value when visitors sort a table, where the text on the page would give another order.
func (r *Renderer) sortValue(property, schema value.Value) string {
	kind := property.Get("type").String()
	content := property.Get(kind)
	if !content.IsSet() {
		return ""
	}
	switch kind {
	case "number":
		return content.String()
	case "checkbox", "boolean":
		if content.Bool() {
			return "1"
		}
		return "0"
	case "date", "created_time", "last_edited_time":
		text := content.String()
		if content.IsObject() {
			text = content.Get("start").String()
		}
		if date, ok := ParseDate(text, r.options.Zone); ok {
			return strconv.FormatInt(date.Unix(), 10)
		}
	case "select", "status":
		for index, option := range schema.Get(kind, "options").List() {
			if option.Get("name").String() == content.Get("name").String() {
				return strconv.Itoa(index)
			}
		}
	case "unique_id":
		return content.Get("number").String()
	case "formula", "rollup":
		return r.sortValue(content, value.Value{})
	}
	return ""
}

// Number reads a number, also the result of a formula or rollup.
func Number(property value.Value) (float64, bool) {
	content := property.Get(property.Get("type").String())
	if content.IsObject() {
		content = content.Get("number")
	}
	if content.IsNumber() {
		return content.Float(), true
	}
	number, err := strconv.ParseFloat(content.String(), 64)
	return number, err == nil && content.IsString()
}

// DateRange gives the start and the end of a date, exactly as Notion wrote them.
func DateRange(property value.Value) (start, end string) {
	kind := property.Get("type").String()
	content := property.Get(kind)
	if kind == "formula" || kind == "rollup" {
		content = content.Get("date")
	}
	if content.IsObject() {
		return content.Get("start").String(), content.Get("end").String()
	}
	if kind == "created_time" || kind == "last_edited_time" {
		return content.String(), ""
	}
	return "", ""
}

func ends(content value.Value) []string {
	if content.IsObject() {
		return []string{content.Get("start").String(), content.Get("end").String()}
	}
	return []string{content.String()}
}

func (r *Renderer) dateRange(content, display value.Value) string {
	var parts []string
	for _, text := range ends(content) {
		date, ok := ParseDate(text, r.options.Zone)
		if !ok {
			continue
		}
		layout := viewDates[display.Get("date_format").String()]
		if layout == "" {
			layout = "Y-m-d"
		}
		if strings.Contains(text, "T") {
			switch display.Get("time_format").String() {
			case "12_hour":
				layout += " g:i A"
			case "hidden":
			default:
				layout += " H:i"
			}
		}
		parts = append(parts, r.language.format(layout, date))
	}
	return strings.Join(unique(parts), " → ")
}

// dateInText writes a date in a sentence, in the format and language of the site.
func (r *Renderer) dateInText(content value.Value) string {
	var parts []string
	last := ""
	for _, text := range ends(content) {
		date, ok := ParseDate(text, r.options.Zone)
		if !ok {
			continue
		}
		day := r.language.format(r.options.DateFormat, date)
		time := ""
		if strings.Contains(text, "T") {
			time = r.language.format(r.options.TimeFormat, date)
		}
		if time != "" && day == last {
			parts = append(parts, time)
		} else {
			parts = append(parts, strings.TrimSpace(day+" "+time))
		}
		last = day
	}
	return strings.Join(unique(parts), " → ")
}

// formatNumber writes a number in one of Notion's formats.
func formatNumber(number float64, format string) string {
	currency := currencies[format]
	if format == "percent" {
		number *= 100
	}
	places := 8
	if currency != "" {
		places = 2
	}
	number = round(number, places)
	_, fraction, _ := strings.Cut(strconv.FormatFloat(number, 'f', 8, 64), ".")
	decimals := len(strings.TrimRight(fraction, "0"))
	if currency != "" && decimals > 0 {
		decimals = 2
	}
	text := strconv.FormatFloat(math.Abs(number), 'f', decimals, 64)
	if format != "" && format != "number" {
		whole, fraction, hasFraction := strings.Cut(text, ".")
		for at := len(whole) - 3; at > 0; at -= 3 {
			whole = whole[:at] + "," + whole[at:]
		}
		text = currency + whole
		if hasFraction {
			text += "." + fraction
		}
		if format == "percent" {
			text += "%"
		}
	}
	if number < 0 {
		text = "-" + text
	}
	return text
}

func (r *Renderer) checkbox(isChecked bool) string {
	if isChecked {
		return `<span class="notion-checkbox is-checked" role="img" aria-label="` + escape(r.language.text("Checked")) + `"></span>`
	}
	return `<span class="notion-checkbox" role="img" aria-label="` + escape(r.language.text("Unchecked")) + `"></span>`
}

func fileAddress(file value.Value) string {
	return file.Get("file", "url").Or(file.Get("external", "url").String())
}

func isImage(file value.Value) bool {
	name := file.Get("name").String()
	dot := strings.LastIndex(name, ".")
	return dot >= 0 && kinds[strings.ToLower(name[dot+1:])] == "image"
}

// attachment is a link to a file, with a small picture of an image.
func (r *Renderer) attachment(file value.Value) string {
	name := file.Get("name").String()
	address := fileAddress(file)
	if address == "" {
		return escape(name)
	}
	address = r.file(address, name, "", "file")
	label := name
	if label == "" {
		label = baseName(address)
	}
	label = escape(label)
	if isImage(file) {
		label = `<img class="notion-thumbnail" src="` + escapeURL(address) + `" alt="` + label + `" loading="lazy">`
	}
	return `<a class="notion-attachment" href="` + escapeURL(address) + `" target="_blank" rel="noopener noreferrer">` + label + `</a>`
}

func tag(option value.Value, class string) string {
	if color := option.Get("color").String(); color != "" && color != "default" {
		class += " notion-tag-" + color
	}
	return `<span class="` + escape(class) + `">` + escape(option.Get("name").String()) + `</span>`
}
