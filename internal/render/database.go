package render

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/Frank-Loong/foldship-engine/internal/notion"
	"github.com/Frank-Loong/foldship-engine/internal/value"
)

// Without a view, Notion does not say which properties a card shows: two keep it readable.
const cardProperties = 2

type property struct {
	name            string
	schema, display value.Value
}

// view is one view of a database with its rows.
type view struct {
	*Renderer
	view    value.Value
	config  value.Value
	records []value.Value
	// all has every property of the database, visible only those that the view shows.
	all, visible []property
	// hasColumns tells whether Notion said which properties are visible.
	hasColumns bool
	covers     map[string]string
}

func (r *Renderer) newView(snapshot notion.Snapshot, schema value.Value) *view {
	if snapshot.Properties.IsSet() {
		schema = snapshot.Properties
	}
	v := &view{Renderer: r, view: snapshot.View, config: snapshot.View.Get("configuration"), records: snapshot.Records, covers: map[string]string{}}
	for _, name := range schema.Keys() {
		v.all = append(v.all, property{name: name, schema: schema.Get(name)})
	}
	v.visible = v.all
	columns := v.config.Get("properties")
	v.hasColumns = columns.IsList()
	if v.hasColumns {
		v.visible = nil
		for _, column := range columns.List() {
			for index := range v.all {
				if !sameID(v.all[index].schema.Get("id").String(), column.Get("property_id").String()) {
					continue
				}
				v.all[index].display = column
				if shown := column.Get("visible"); !shown.IsSet() || shown.Bool() {
					v.visible = append(v.visible, v.all[index])
				}
				break
			}
		}
	}
	return v
}

// sameID compares the IDs of properties, which views write sometimes encoded, sometimes not.
func sameID(a, b string) bool {
	decode := func(id string) string {
		if decoded, err := url.PathUnescape(id); err == nil {
			return decoded
		}
		return id
	}
	return b != "" && decode(a) == decode(b)
}

func (v *view) find(id string) string {
	for _, property := range v.all {
		if sameID(property.schema.Get("id").String(), id) {
			return property.name
		}
	}
	return ""
}

func (v *view) schema(name string) value.Value {
	for _, property := range v.all {
		if property.name == name {
			return property.schema
		}
	}
	return value.Value{}
}

// first finds a property by type. The first type that exists wins.
func (v *view) first(types ...string) string {
	for _, kind := range types {
		for _, property := range v.all {
			if property.schema.Get("type").String() == kind {
				return property.name
			}
		}
	}
	return ""
}

// database shows a database the way its views in Notion do.
func (r *Renderer) database(id, title string) string {
	info, err := r.client.Database(r.ctx, id)
	if notion.IsInaccessible(err) {
		if title == "" {
			title = r.language.text("Database")
		}
		return `<div class="notion-database notion-database-empty">` + escape(title) + `</div>`
	}
	check(err)
	if name := PlainText(info.Get("title")); name != "" {
		title = name
	}
	snapshots, err := r.client.Views(r.ctx, id, r.options.AllViews)
	if err != nil && !notion.IsInaccessible(err) && !notion.IsWrongKind(err) {
		check(err)
	}
	if len(snapshots) == 0 {
		rows, err := r.client.Rows(r.ctx, id)
		check(err)
		snapshots = []notion.Snapshot{{Records: rows}}
	}

	heading := ""
	if title != "" {
		heading = `<h4 class="notion-database-title">` + escape(title) + `</h4>`
	}
	schema := info.Get("properties")
	if len(snapshots) == 1 {
		layout := layoutOf(snapshots[0].View, title)
		return `<div class="notion-database notion-database-` + layout + `">` + heading + r.renderView(layout, snapshots[0], schema) + `</div>`
	}
	var tabs []tab
	for _, snapshot := range snapshots {
		layout := layoutOf(snapshot.View, "")
		name := snapshot.View.Get("name").String()
		if name == "" {
			name = r.layoutName(layout)
		}
		tabs = append(tabs, tab{title: escape(name), content: r.renderView(layout, snapshot, schema)})
	}
	return `<div class="notion-database">` + heading + tabsHTML(tabs) + `</div>`
}

var layoutNames = map[string]string{
	"table": "Table", "board": "Board", "gallery": "Gallery", "list": "List", "calendar": "Calendar", "timeline": "Timeline",
	"chart": "Chart", "map": "Map", "form": "Form", "dashboard": "Dashboard", "custom": "",
}

func (r *Renderer) layoutName(layout string) string {
	if name := layoutNames[layout]; name != "" {
		return r.language.text(name)
	}
	return r.language.text("Database view")
}

var layoutTitles = []struct {
	layout string
	title  *regexp.Regexp
}{
	{"gallery", regexp.MustCompile(`(?i)gallery|画廊`)},
	{"board", regexp.MustCompile(`(?i)board|看板`)},
	{"list", regexp.MustCompile(`(?i)list|列表`)},
	{"calendar", regexp.MustCompile(`(?i)calendar|日历`)},
	{"timeline", regexp.MustCompile(`(?i)timeline|时间线`)},
}

// layoutOf tells how a view appears: as in Notion, or as the title suggests.
func layoutOf(view value.Value, title string) string {
	kind := view.Get("type").String()
	if _, isKnown := layoutNames[kind]; isKnown {
		return kind
	}
	for _, entry := range layoutTitles {
		if entry.title.MatchString(title) {
			return entry.layout
		}
	}
	return "table"
}

func (r *Renderer) renderView(layout string, snapshot notion.Snapshot, schema value.Value) string {
	v := r.newView(snapshot, schema)
	switch layout {
	case "form":
		if v.config.Get("is_form_closed").Bool() {
			return `<p class="notion-database-note">` + escape(r.language.text("This form is closed")) + `</p>`
		}
		return v.linkToNotion(r.language.text("Fill in the form"))
	case "custom":
		return v.linkToNotion(r.language.text("View in Notion"))
	case "dashboard":
		return v.dashboard(snapshot.Widgets, schema)
	}
	if len(v.records) == 0 {
		return r.emptyNote()
	}
	if layout == "chart" {
		return v.chart()
	}
	if layout == "gallery" || layout == "board" {
		v.readCovers()
	}
	switch layout {
	case "calendar":
		return v.calendar()
	case "timeline":
		return v.timeline()
	case "map":
		return v.places()
	case "board":
		return v.grouped(v.config.Get("sub_group_by"), v.board)
	case "gallery":
		return v.grouped(v.config.Get("group_by"), v.gallery)
	case "list":
		return v.grouped(v.config.Get("group_by"), v.list)
	}
	return v.grouped(v.config.Get("group_by"), v.table)
}

func (r *Renderer) emptyNote() string {
	return `<p class="notion-database-note">` + escape(r.language.text("No entries")) + `</p>`
}

func (v *view) linkToNotion(label string) string {
	address := v.view.Get("url").String()
	if address == "" {
		return ""
	}
	return `<p class="notion-database-link">` + outside(address, escape(label)) + `</p>`
}

// properties lists what a card shows below its title, except for some properties that appear in another way.
func (v *view) properties(record value.Value, limit int, hasNames bool, except ...string) string {
	html := ""
	for _, column := range v.visible {
		property := record.Get("properties", column.name)
		if contains(except, column.name) || property.Get("type").String() == "title" {
			continue
		}
		content := v.propertyHTML(property, column.schema, column.display)
		if content == "" || limit == 0 {
			continue
		}
		limit--
		html += `<div class="notion-card-property">`
		if hasNames {
			html += `<span class="notion-property-name">` + escape(column.name) + `</span> `
		}
		html += content + `</div>`
	}
	if html == "" {
		return ""
	}
	return `<div class="notion-card-properties">` + html + `</div>`
}

func contains(names []string, name string) bool {
	for _, entry := range names {
		if entry == name {
			return true
		}
	}
	return false
}

func (v *view) title(record value.Value) string {
	title := PageTitle(record)
	if title == "" {
		title = v.language.text("Untitled")
	}
	html := ""
	if icon := v.icon(record.Get("icon")); icon != "" {
		html = `<span class="notion-icon">` + icon + `</span>`
	}
	if _, address := v.site.Page(notion.Normalize(record.Get("id").String())); address != "" {
		return html + `<a href="` + escapeURL(address) + `">` + escape(title) + `</a>`
	}
	if address := record.Get("public_url").Or(record.Get("url").String()); address != "" {
		return html + outside(address, escape(title))
	}
	return html + escape(title)
}

// card has the title and the properties of a row, for calendars, timelines and maps.
func (v *view) card(record value.Value, except ...string) string {
	html := `<div class="notion-card-title">` + v.title(record) + `</div>`
	if v.hasColumns {
		html += v.properties(record, -1, false, except...)
	}
	return html
}

// grouped shows the rows in groups that can be folded, or as they are.
func (v *view) grouped(config value.Value, layout func([]value.Value) string) string {
	name := v.find(config.Get("property_id").String())
	if name == "" {
		return layout(v.records)
	}
	html := ""
	for _, group := range v.groups(v.records, name, config, true, false) {
		if len(group.records) > 0 {
			html += `<details class="notion-group" open><summary>` + group.html() + `</summary>` + layout(group.records) + `</details>`
		}
	}
	return html
}

func (v *view) table(records []value.Value) string {
	titleName := v.first("title")
	var columns []property
	for _, column := range v.visible {
		if column.name != titleName {
			columns = append(columns, column)
		}
	}
	align := func(column property) string {
		if column.schema.Get("type").String() == "number" {
			return ` class="notion-table-number"`
		}
		return ""
	}
	heading := titleName
	if heading == "" {
		heading = v.language.text("Title")
	}
	var html strings.Builder
	html.WriteString(`<div class="notion-table-wrap"><table class="notion-table"><thead><tr><th scope="col">` + escape(heading) + `</th>`)
	for _, column := range columns {
		html.WriteString(`<th scope="col"` + align(column) + `>` + escape(column.name) + `</th>`)
	}
	html.WriteString(`</tr></thead><tbody>`)
	for _, record := range records {
		html.WriteString(`<tr><td class="notion-table-title-cell">` + v.title(record) + `</td>`)
		for _, column := range columns {
			property := record.Get("properties", column.name)
			html.WriteString(`<td` + align(column))
			if sort := v.sortValue(property, column.schema); sort != "" {
				html.WriteString(` data-sort="` + escape(sort) + `"`)
			}
			html.WriteString(`>` + v.propertyHTML(property, column.schema, column.display) + `</td>`)
		}
		html.WriteString(`</tr>`)
	}
	return html.String() + `</tbody></table></div>`
}

func (v *view) gallery(records []value.Value) string {
	limit := cardProperties
	if v.hasColumns {
		limit = -1
	}
	html := `<div class="notion-gallery-grid` + v.coverClasses() + `">`
	for _, record := range records {
		html += `<div class="notion-gallery-item">` + v.cover(record, "notion-gallery-cover") +
			`<div class="notion-gallery-content"><div class="notion-gallery-title">` + v.title(record) + `</div>` + v.properties(record, limit, true) + `</div></div>`
	}
	return html + `</div>`
}

func (v *view) board(records []value.Value) string {
	config := v.config.Get("group_by")
	hideEmpty := !config.IsSet() || config.Get("hide_empty_groups").Bool()
	name := v.find(config.Get("property_id").String())
	if name == "" {
		name = v.first("status", "select")
	}
	html := `<div class="notion-board-columns` + v.coverClasses() + `">`
	for _, group := range v.groups(records, name, config, hideEmpty, false) {
		html += `<div class="notion-board-column"><div class="notion-board-header">` + group.html() + `</div><div class="notion-board-items">`
		for _, record := range group.records {
			html += `<div class="notion-board-item">` + v.cover(record, "notion-board-cover") + `<div class="notion-board-title">` + v.title(record) + `</div>`
			if v.hasColumns {
				html += v.properties(record, -1, true, name)
			}
			html += `</div>`
		}
		html += `</div></div>`
	}
	return html + `</div>`
}

func (v *view) list(records []value.Value) string {
	html := `<ul class="notion-database-list-items">`
	for _, record := range records {
		html += `<li>` + v.card(record) + `</li>`
	}
	return html + `</ul>`
}

func (v *view) dashboard(widgets map[string]notion.Snapshot, schema value.Value) string {
	html := ""
	for _, row := range v.config.Get("rows").List() {
		cells := ""
		for _, widget := range row.Get("widgets").List() {
			snapshot, isKnown := widgets[widget.Get("view_id").String()]
			if !isKnown {
				continue
			}
			width := 12
			if size := widget.Get("width"); size.IsSet() {
				width = max(1, min(12, size.Int()))
			}
			layout := layoutOf(snapshot.View, "")
			cells += `<section class="notion-dashboard-widget notion-database-` + layout + `" style="flex-grow: ` + strconv.Itoa(width) + `">`
			if name := snapshot.View.Get("name").String(); name != "" {
				cells += `<h5 class="notion-dashboard-title">` + escape(name) + `</h5>`
			}
			if layout != "dashboard" {
				cells += v.renderView(layout, snapshot, schema)
			}
			cells += `</section>`
		}
		if cells != "" {
			html += `<div class="notion-dashboard-row">` + cells + `</div>`
		}
	}
	if html == "" {
		return v.emptyNote()
	}
	return html
}

// readCovers finds the pictures on the cards.
func (v *view) readCovers() {
	source := v.config.Get("cover")
	kind := source.Get("type").String()
	name := ""
	if kind == "property" {
		name = v.find(source.Get("property_id").String())
	}
	var ids []string
	for _, record := range v.records {
		file := record.Get("cover")
		if kind == "property" {
			file = value.Value{}
			for _, candidate := range record.Get("properties", name, "files").List() {
				if isImage(candidate) {
					file = candidate
					break
				}
			}
		}
		id := record.Get("id").String()
		if address := file.Get("external", "url").Or(file.Get("file", "url").String()); address != "" {
			v.covers[id] = address
		}
		ids = append(ids, id)
	}
	if kind == "page_content" {
		for id, address := range v.client.FirstImages(v.ctx, ids) {
			if address != "" {
				v.covers[id] = address
			}
		}
	}
}

func (v *view) coverClasses() string {
	classes := ""
	if size := v.config.Get("cover_size").String(); size == "small" || size == "large" {
		classes = " is-" + size
	}
	if v.config.Get("cover_aspect").String() == "contain" {
		classes += " is-contained"
	}
	return classes
}

func (v *view) cover(record value.Value, class string) string {
	address := v.covers[record.Get("id").String()]
	if address == "" {
		return ""
	}
	return `<div class="` + class + `"><img src="` + escapeURL(v.file(address, "", "", "image")) + `" alt="" loading="lazy"></div>`
}
