package render

import (
	"cmp"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Frank-Loong/foldship-engine/internal/value"
)

// Most days, weeks or months without rows that are added between those with rows.
const maxDates = 120

// order is the place of a group among the others: a number or a text.
type order struct {
	number float64
	text   string
	isText bool
}

func at(number float64) order { return order{number: number} }
func named(text string) order { return order{text: text, isText: true} }

func (a order) compare(b order) int {
	if a.isText && b.isText {
		return cmp.Compare(a.text, b.text)
	}
	if !a.isText && !b.isText {
		return cmp.Compare(a.number, b.number)
	}
	write := func(o order) string {
		if o.isText {
			return o.text
		}
		return value.Number(o.number)
	}
	return cmp.Compare(write(a), write(b))
}

// group has a label, its colour and the rows that belong to it.
type group struct {
	label, color string
	order        order
	records      []value.Value
}

func (g group) html() string {
	return `<span class="notion-tag notion-tag-` + escape(g.color) + `">` + escape(g.label) + `</span> <span class="notion-group-count">` + strconv.Itoa(len(g.records)) + `</span>`
}

type grouping struct {
	*Renderer
	schema, config value.Value
	kind           string
	options        []group
	statusGroups   map[string]string // Names of the status groups by option ID.
}

// by is how dates, numbers and texts are divided. Formulas say it one level deeper.
func (g *grouping) by() value.Value { return g.setting("group_by") }

func (g *grouping) setting(name string) value.Value {
	if nested := g.config.Get("group_by"); nested.IsObject() {
		if setting := nested.Get(name); setting.IsSet() {
			return setting
		}
		if name == "group_by" {
			return value.Value{}
		}
	}
	return g.config.Get(name)
}

// groups sorts rows by a property, as boards, grouped tables and charts show them.
// With fillDates, days or months without rows are groups, too.
func (v *view) groups(records []value.Value, name string, config value.Value, hideEmpty, fillDates bool) []group {
	schema := v.schema(name)
	g := &grouping{Renderer: v.Renderer, schema: schema, config: config, kind: schema.Get("type").String(), statusGroups: map[string]string{}}
	var options []value.Value
	switch g.kind {
	case "select", "multi_select", "status":
		options = schema.Get(g.kind, "options").List()
	}
	if g.kind == "status" && g.by().String() == "group" {
		options = schema.Get("status", "groups").List()
		for _, entry := range options {
			for _, id := range entry.Get("option_ids").List() {
				if _, isKnown := g.statusGroups[id.String()]; !isKnown {
					g.statusGroups[id.String()] = entry.Get("name").String()
				}
			}
		}
	}
	for index, option := range options {
		g.options = append(g.options, group{label: option.Get("name").String(), color: option.Get("color").Or("default"), order: at(float64(index))})
	}

	all := slices.Clone(g.options)
	index := map[string]int{}
	for number, entry := range all {
		index[entry.label] = number
	}
	hasRows := false
	var rest []value.Value
	for _, record := range records {
		found := g.labels(record.Get("properties", name))
		seen := map[string]bool{}
		for _, entry := range found {
			if seen[entry.label] {
				continue
			}
			seen[entry.label] = true
			number, isKnown := index[entry.label]
			if !isKnown {
				number = len(all)
				index[entry.label] = number
				all = append(all, entry)
			}
			all[number].records = append(all[number].records, record)
			hasRows = true
		}
		if len(found) == 0 {
			rest = append(rest, record)
		}
	}
	if fillDates && hasRows {
		for _, entry := range g.datesBetween(all) {
			if _, isKnown := index[entry.label]; !isKnown {
				index[entry.label] = len(all)
				all = append(all, entry)
			}
		}
	}
	if hideEmpty {
		all = slices.DeleteFunc(all, func(entry group) bool { return len(entry.records) == 0 })
	}
	slices.SortStableFunc(all, func(a, b group) int {
		if a.order.isText {
			other := b.order.text
			if !b.order.isText {
				other = value.Number(b.order.number)
			}
			return naturalCompare(a.order.text, other)
		}
		return a.order.compare(b.order)
	})
	if config.Get("sort", "type").String() == "descending" {
		slices.Reverse(all)
	}
	if len(rest) > 0 {
		all = append(all, group{label: v.language.text("Uncategorized"), color: "gray", order: at(math.MaxInt64), records: rest})
	}
	return all
}

// naturalCompare puts "item 9" before "item 10", and ignores case.
func naturalCompare(a, b string) int {
	isDigit := func(text string, i int) bool { return i < len(text) && text[i] >= '0' && text[i] <= '9' }
	a, b = strings.ToUpper(a), strings.ToUpper(b)
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		if isDigit(a, i) && isDigit(b, j) {
			start, other := i, j
			for isDigit(a, i) {
				i++
			}
			for isDigit(b, j) {
				j++
			}
			first, second := strings.TrimLeft(a[start:i], "0"), strings.TrimLeft(b[other:j], "0")
			if result := cmp.Or(cmp.Compare(len(first), len(second)), cmp.Compare(first, second)); result != 0 {
				return result
			}
			continue
		}
		if a[i] != b[j] {
			return cmp.Compare(a[i], b[j])
		}
		i++
		j++
	}
	return cmp.Compare(len(a)-i, len(b)-j)
}

// labels are the groups of one value: several for a list, none when it is empty.
func (g *grouping) labels(property value.Value) []group {
	kind := property.Get("type").String()
	content := property.Get(kind)
	if !content.IsSet() || (content.IsString() && content.String() == "") || (content.IsList() && len(content.List()) == 0) {
		return nil
	}
	switch kind {
	case "formula", "rollup":
		return g.labels(content)
	case "array":
		var all []group
		for _, item := range content.List() {
			all = append(all, g.labels(item)...)
		}
		return all
	case "checkbox", "boolean":
		if content.Bool() {
			return []group{{label: g.language.text("Checked"), color: "green", order: at(1)}}
		}
		return []group{{label: g.language.text("Unchecked"), color: "gray", order: at(0)}}
	case "select", "status":
		return []group{g.option(content)}
	case "multi_select":
		var all []group
		for _, option := range content.List() {
			all = append(all, g.option(option))
		}
		return all
	case "number":
		return []group{g.number(content.Float())}
	case "date", "created_time", "last_edited_time":
		if date, ok := ParseDate(ends(content)[0], g.Renderer.options.Zone); ok {
			return []group{g.date(date)}
		}
		return nil
	case "people", "relation":
		var all []group
		for _, item := range content.List() {
			if name := g.PropertyText(value.Object("type", kind, kind, []value.Value{item})); name != "" {
				all = append(all, group{label: name, color: "default", order: named(name)})
			}
		}
		return all
	}
	text := strings.TrimSpace(g.PropertyText(property))
	if text != "" && g.by().String() == "alphabet_prefix" {
		text = strings.ToUpper(string([]rune(text)[:1]))
	}
	if text == "" {
		return nil
	}
	return []group{{label: text, color: "default", order: named(text)}}
}

func (g *grouping) option(option value.Value) group {
	name, isGrouped := g.statusGroups[option.Get("id").String()]
	if !isGrouped {
		name = option.Get("name").String()
	}
	for _, known := range g.options {
		if known.label == name {
			return known
		}
	}
	return group{label: name, color: option.Get("color").Or("default"), order: at(float64(len(g.options)))}
}

func (g *grouping) number(number float64) group {
	format := func(number float64) string {
		return formatNumber(number, g.schema.Get("number", "format").String())
	}
	label := func(text string, place float64) group { return group{label: text, color: "default", order: at(place)} }
	size := g.setting("range_size").Float()
	if size <= 0 {
		return label(format(number), number)
	}
	start, end := g.setting("range_start").Float(), math.Inf(1)
	if limit := g.setting("range_end"); limit.IsSet() {
		end = limit.Float()
	}
	if number < start {
		return label("< "+format(start), math.Inf(-1))
	}
	if number >= end {
		return label("≥ "+format(end), math.Inf(1))
	}
	from := start + size*math.Floor((number-start)/size)
	return label(format(from)+" – "+format(math.Min(end, from+size)), from)
}

// ---------- Dates

// unit is the length of the groups. "relative" (today, last week, ...) would be wrong as soon as the page is a day old.
func (g *grouping) unit() string {
	switch unit := g.by().String(); unit {
	case "day", "week", "year":
		return unit
	}
	return "month"
}

// date gives the group of a day. Its order is the first day as text.
func (g *grouping) date(date time.Time) group {
	first := midnight(date)
	layout := "Y-m-d"
	switch g.unit() {
	case "week":
		start := 1
		if day := g.setting("start_day_of_week"); day.IsSet() {
			start = day.Int()
		}
		first = first.AddDate(0, 0, -((int(first.Weekday()) - start + 7) % 7))
	case "month":
		first = first.AddDate(0, 0, 1-first.Day())
		layout = g.language.text("M Y")
	case "year":
		first = first.AddDate(0, 0, 1-first.YearDay())
		layout = "Y"
	}
	label := g.language.format(layout, first)
	if g.unit() == "week" {
		label += " – " + first.AddDate(0, 0, 6).Format("01-02")
	}
	return group{label: label, color: "default", order: named(first.Format(time.DateOnly))}
}

var isDay = regexp.MustCompile(`^\d{4}-\d\d-\d\d$`)

func (g *grouping) datesBetween(known []group) []group {
	first, last := known[0].order, known[0].order
	for _, entry := range known {
		if entry.order.compare(first) < 0 {
			first = entry.order
		}
		if entry.order.compare(last) > 0 {
			last = entry.order
		}
	}
	day, ok := ParseDate(first.text, g.Renderer.options.Zone)
	if !ok || !isDay.MatchString(first.text) {
		return nil
	}
	var all []group
	for count := 0; count <= maxDates; count++ {
		date := day
		switch g.unit() {
		case "day":
			date = day.AddDate(0, 0, count)
		case "week":
			date = day.AddDate(0, 0, 7*count)
		case "month":
			date = day.AddDate(0, count, 0)
		case "year":
			date = day.AddDate(count, 0, 0)
		}
		if entry := g.date(date); entry.order.compare(last) < 0 {
			all = append(all, entry)
		}
	}
	return all
}
