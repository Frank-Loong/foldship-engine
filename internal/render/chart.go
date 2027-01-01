package render

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Frank-Loong/foldship-engine/internal/value"
)

// Colours by their name in Notion, in the order in which neighbours are easiest to tell apart.
var chartColors = []string{"blue", "orange", "teal", "yellow", "pink", "green", "purple", "red"}

var chartHeights = map[string]int{"small": 180, "medium": 260, "large": 360, "extra_large": 480}

// Most labels below a line.
const maxLabels = 6

type series struct{ label, color string }

type category struct {
	series
	order  order
	values []*float64 // One for each series; nil without a value.
}

// chart is drawn with HTML and SVG, without a script. It comes with its numbers as a table, so nothing depends on
// colours or on pointing at a bar.
type chart struct {
	*view
	kind       string
	series     []series
	categories []category
	low, high  float64
}

func (v *view) chart() string {
	c := &chart{view: v, kind: v.config.Get("chart_type").Or("column")}
	content := ""
	if c.kind == "number" {
		content = c.number()
	} else {
		c.read()
		switch c.kind {
		case "donut":
			content = c.donut()
		case "line":
			content = c.legend() + c.line() + c.numbers()
		case "bar":
			content = c.legend() + c.bars() + c.numbers()
		default:
			c.kind = "column"
			content = c.legend() + c.columns() + c.numbers()
		}
	}
	height, isKnown := chartHeights[v.config.Get("height").String()]
	if !isKnown {
		height = chartHeights["medium"]
	}
	html := `<figure class="notion-chart notion-chart-` + c.kind + `" style="--notion-chart-height: ` + strconv.Itoa(height) + `px">` + content
	if caption := v.config.Get("caption").String(); caption != "" {
		html += `<figcaption class="notion-caption">` + escape(caption) + `</figcaption>`
	}
	return html + `</figure>`
}

// ---------- Data

func (c *chart) read() {
	if c.config.Get("x_axis").Bool() || !c.config.Get("x_axis_property_id").Bool() {
		c.readGroups()
	} else {
		c.readRows()
	}
	total := func(entry category) (sum float64) {
		for _, number := range entry.values {
			if number != nil {
				sum += *number
			}
		}
		return sum
	}
	compare := map[string]func(a, b category) int{
		"x_ascending":  func(a, b category) int { return a.order.compare(b.order) },
		"x_descending": func(a, b category) int { return b.order.compare(a.order) },
		"y_ascending":  func(a, b category) int { return at(total(a)).compare(at(total(b))) },
		"y_descending": func(a, b category) int { return at(total(b)).compare(at(total(a))) },
	}[c.config.Get("sort").String()]
	if compare != nil {
		slices.SortStableFunc(c.categories, compare)
	}
	if c.kind == "line" && c.config.Get("cumulative").Bool() {
		sums := make([]float64, len(c.series))
		for _, entry := range c.categories {
			for index, number := range entry.values {
				if number != nil {
					sums[index] += *number
				}
				entry.values[index] = new(sums[index])
			}
		}
	}
	c.setColors()
}

func (c *chart) readGroups() {
	axis, stack := c.config.Get("x_axis"), c.config.Get("stack_by")
	hide := axis.Get("hide_empty_groups")
	if !hide.IsSet() {
		hide = c.config.Get("hide_empty_groups")
	}
	hideEmpty := !hide.IsSet() || hide.Bool()
	stackName := c.find(stack.Get("property_id").String())
	split := func(records []value.Value) []group { return c.groups(records, stackName, stack, true, false) }
	if stackName == "" {
		c.series = []series{c.measure("y_axis")}
	} else {
		for _, part := range split(c.records) {
			c.series = append(c.series, series{part.label, part.color})
		}
	}
	for _, entry := range c.groups(c.records, c.find(axis.Get("property_id").String()), axis, hideEmpty, !hideEmpty || c.kind == "line") {
		result := category{series: series{entry.label, entry.color}, order: entry.order}
		if stackName == "" {
			result.values = []*float64{c.aggregate(entry.records, c.config.Get("y_axis"))}
		} else {
			parts := map[string][]value.Value{}
			for _, part := range split(entry.records) {
				parts[part.label] = part.records
			}
			for _, one := range c.series {
				result.values = append(result.values, c.aggregate(parts[one.label], c.config.Get("y_axis")))
			}
		}
		c.categories = append(c.categories, result)
	}
}

// readRows makes each row a point of its own.
func (c *chart) readRows() {
	x := c.find(c.config.Get("x_axis_property_id").String())
	y := c.find(c.config.Get("y_axis_property_id").String())
	c.series = []series{{y, "default"}}
	for _, record := range c.records {
		label := c.PropertyText(record.Get("properties", x))
		entry := category{series: series{label, "default"}, order: named(label), values: []*float64{nil}}
		if number, ok := Number(record.Get("properties", y)); ok {
			entry.values[0] = &number
		}
		c.categories = append(c.categories, entry)
	}
}

var aggregators = map[string]string{
	"count": "Count", "sum": "Sum", "average": "Average", "median": "Median", "min": "Minimum", "max": "Maximum", "range": "Range",
	"unique": "Unique values", "empty": "Empty", "not_empty": "Filled in", "checked": "Checked", "unchecked": "Unchecked",
}

// measure tells what the chart measures.
func (c *chart) measure(field string) series {
	config := c.config.Get(field)
	kind := aggregators[strings.TrimPrefix(config.Get("aggregator").Or("count"), "percent_")]
	if kind != "" {
		kind = c.language.text(kind)
	}
	return series{join([]string{c.find(config.Get("property_id").String()), kind}, " · "), "default"}
}

func (c *chart) aggregate(records []value.Value, config value.Value) *float64 {
	aggregator := config.Get("aggregator").Or("count")
	name := c.find(config.Get("property_id").String())
	rows := len(records)
	if aggregator == "count" || name == "" {
		return new(float64(rows))
	}
	var numbers []float64
	var texts []string
	items := 0
	for _, record := range records {
		property := record.Get("properties", name)
		start, _ := DateRange(property)
		if start != "" {
			if date, ok := ParseDate(start, c.options.Zone); ok {
				numbers = append(numbers, float64(date.Unix()))
			}
		} else if number, ok := Number(property); ok {
			numbers = append(numbers, number)
		}
		if text := c.PropertyText(property); text != "" {
			texts = append(texts, text)
			items += max(1, len(property.Get(property.Get("type").String()).List()))
		}
	}
	slices.Sort(numbers)
	filled := len(texts)
	share := func(part int) *float64 {
		if rows == 0 {
			return nil
		}
		return new(float64(part) / float64(rows))
	}
	switch aggregator {
	case "count_values":
		return new(float64(items))
	case "unique":
		return new(float64(len(unique(texts))))
	case "not_empty", "checked":
		return new(float64(filled))
	case "empty", "unchecked":
		return new(float64(rows - filled))
	case "percent_not_empty", "percent_checked":
		return share(filled)
	case "percent_empty", "percent_unchecked":
		return share(rows - filled)
	}
	if len(numbers) == 0 {
		if aggregator == "sum" {
			return new(0.0)
		}
		return nil
	}
	sum := 0.0
	for _, number := range numbers {
		sum += number
	}
	last := len(numbers) - 1
	switch aggregator {
	case "average":
		return new(sum / float64(len(numbers)))
	case "median":
		return new((numbers[last/2] + numbers[(last+1)/2]) / 2)
	case "min", "earliest_date":
		return new(numbers[0])
	case "max", "latest_date":
		return new(numbers[last])
	case "range":
		return new(numbers[last] - numbers[0])
	case "date_range":
		return new((numbers[last] - numbers[0]) / 86400)
	}
	return &sum
}

func (c *chart) format(number *float64, field string) string {
	if number == nil {
		return "–"
	}
	config := c.config.Get(field)
	aggregator := config.Get("aggregator").String()
	switch {
	case strings.HasPrefix(aggregator, "percent_"):
		return formatNumber(round(*number, 3), "percent")
	case aggregator == "earliest_date" || aggregator == "latest_date":
		return time.Unix(int64(*number), 0).In(c.options.Zone).Format(time.DateOnly)
	case aggregator == "date_range":
		return strings.Replace(c.language.text("%s days"), "%s", formatNumber(round(*number, 0), "number_with_commas"), 1)
	}
	format := ""
	switch aggregator {
	case "", "sum", "average", "median", "min", "max", "range":
		name := c.find(config.Get("property_id").Or(c.config.Get("y_axis_property_id").String()))
		format = c.schema(name).Get("number", "format").String()
	}
	places := 2
	if format == "percent" {
		places = 4
	}
	if format == "" || format == "number" {
		format = "number_with_commas"
	}
	return formatNumber(round(*number, places), format)
}

func (c *chart) y(number float64) string { return c.format(&number, "y_axis") }

// ---------- Colours

func (c *chart) setColors() {
	theme := c.config.Get("color_theme").Or("auto")
	if len(c.series) > 1 {
		for index, color := range distinctColors(c.series) {
			c.series[index].color = color
		}
		return
	}
	color := chartColors[0]
	if slices.Contains(chartColors, theme) || theme == "gray" {
		color = theme
	}
	entries := make([]series, len(c.categories))
	for index, entry := range c.categories {
		entries[index] = entry.series
	}
	var colors []string
	if c.kind == "donut" || theme == "colorful" || (theme == "auto" && haveOwnColors(entries)) {
		colors = distinctColors(entries)
	}
	for index := range c.categories {
		c.categories[index].color = color
		if colors != nil {
			c.categories[index].color = colors[index]
		}
	}
	for index := range c.series {
		c.series[index].color = color
	}
}

// haveOwnColors tells whether the colours in Notion tell the entries apart.
func haveOwnColors(entries []series) bool {
	seen := map[string]bool{"default": true}
	for _, entry := range entries {
		if seen[entry.color] {
			return false
		}
		seen[entry.color] = true
	}
	return true
}

// distinctColors never repeats a colour: beyond the last one, the name has to do.
func distinctColors(entries []series) []string {
	isOwn := haveOwnColors(entries)
	colors := make([]string, len(entries))
	for index, entry := range entries {
		switch {
		case isOwn:
			colors[index] = entry.color
		case index < len(chartColors):
			colors[index] = chartColors[index]
		default:
			colors[index] = "gray"
		}
	}
	return colors
}

func colorClass(color string) string {
	if slices.Contains(chartColors, color) {
		return "notion-series-" + color
	}
	return "notion-series-gray"
}

// ---------- Drawing

func (c *chart) number() string {
	html := ""
	if !c.config.Get("hide_title").Bool() {
		html = `<span class="notion-chart-number-label">` + escape(c.measure("value").label) + `</span>`
	}
	return html + `<strong class="notion-chart-number-value">` + escape(c.format(c.aggregate(c.records, c.config.Get("value")), "value")) + `</strong>`
}

func percent(number float64) string { return rounded(number, 2) }

func (c *chart) donut() string {
	var parts []category
	total := 0.0
	for _, entry := range c.categories {
		if number := entry.values[0]; number != nil && *number > 0 {
			parts = append(parts, entry)
			total += *number
		}
	}
	if total <= 0 {
		return ""
	}
	gap := 0.0
	if len(parts) > 1 {
		gap = 0.6
	}
	start, rings, items := 0.0, "", ""
	for _, part := range parts {
		share := 100 * *part.values[0] / total
		name := part.label
		if name == "" {
			name = c.language.text("Untitled")
		}
		text, class := c.y(*part.values[0]), colorClass(part.color)
		rings += `<circle class="` + class + `" cx="21" cy="21" r="15.915" pathLength="100" stroke-dasharray="` + percent(max(0.4, share-gap)) + ` 100" stroke-dashoffset="` + percent(-start) + `"><title>` + escape(name+": "+text) + `</title></circle>`
		items += `<li class="` + class + `"><span>` + escape(name) + `</span> <span>` + escape(text) + `</span> <span>` + rounded(share, 0) + `%</span></li>`
		start += share
	}
	return `<div class="notion-chart-ring"><svg viewBox="0 0 42 42" aria-hidden="true">` + rings + `</svg><span class="notion-chart-total">` + escape(c.y(total)) + `</span></div><ul class="notion-chart-legend">` + items + `</ul>`
}

func (c *chart) columns() string {
	c.setScale()
	groups := ""
	for _, entry := range c.categories {
		groups += `<div class="notion-chart-group"><div class="notion-chart-track">` + c.marks(entry, "bottom", "height") + `</div><span class="notion-chart-label">` + escape(entry.label) + `</span></div>`
	}
	return `<div class="notion-chart-plot" aria-hidden="true">` + c.axis() + `<div class="notion-chart-area">` + c.lines() + groups + `</div></div>`
}

func (c *chart) bars() string {
	c.setScale()
	rows := ""
	for _, entry := range c.categories {
		rows += `<div class="notion-chart-group"><span class="notion-chart-label">` + escape(entry.label) + `</span><div class="notion-chart-track">` + c.marks(entry, "left", "width") + `</div></div>`
	}
	return `<div class="notion-chart-plot" aria-hidden="true">` + rows + `</div>`
}

// marks are the bars of one category, on top of or next to each other.
func (c *chart) marks(entry category, edge, size string) string {
	html := ""
	isSingle := len(c.series) == 1
	isShaded := c.config.Get("color_by_value").Bool() && isSingle && c.high > 0
	positive, negative, sum := 0.0, 0.0, 0.0
	for _, number := range entry.values {
		if number != nil {
			sum += math.Abs(*number)
		}
	}
	for index, number := range entry.values {
		if number == nil || (*number == 0 && !isSingle) {
			continue
		}
		length := *number
		if c.isPercent() && sum > 0 {
			length = 100 * length / sum
		}
		from := 0.0
		if !c.isBeside() {
			if length < 0 {
				from = negative
				negative += length
			} else {
				from = positive
				positive += length
			}
		}
		start, end := c.position(min(from, from+length)), c.position(max(from, from+length))
		name, color := entry.label, entry.color
		if !isSingle {
			name += " · " + c.series[index].label
			color = c.series[index].color
		}
		style := edge + ": " + percent(start) + "%; " + size + ": " + percent(end-start) + "%"
		if isShaded {
			style += "; opacity: " + percent(0.35+0.65*max(0, *number)/c.high)
		}
		class := colorClass(color)
		if *number < 0 {
			class += " is-negative"
		}
		text := c.y(*number)
		mark := `<span class="notion-chart-mark ` + class + `" style="` + style + `" title="` + escape(name+": "+text) + `">`
		if c.isBeside() || isSingle {
			mark += c.label(text, c.config.Get("show_data_labels").Bool())
		}
		mark += `</span>`
		if c.isBeside() {
			mark = `<div class="notion-chart-slot">` + mark + `</div>`
		}
		html += mark
	}
	return html
}

func (c *chart) label(text string, isShown bool) string {
	if isShown {
		return `<span class="notion-chart-value is-shown">` + escape(text) + `</span>`
	}
	return `<span class="notion-chart-value">` + escape(text) + `</span>`
}

func (c *chart) line() string {
	c.setScale()
	count := len(c.categories)
	left := func(index int) float64 {
		if count < 2 {
			return 50
		}
		return 100 * float64(index) / float64(count-1)
	}
	paths, dots, labels := "", "", ""
	for number, one := range c.series {
		class := colorClass(one.color)
		var points [][2]float64
		for index, entry := range c.categories {
			if entry.values[number] == nil {
				continue
			}
			position, text := c.position(*entry.values[number]), c.y(*entry.values[number])
			points = append(points, [2]float64{left(index), 100 - position})
			name := entry.label
			if len(c.series) > 1 {
				name += " · " + one.label
			}
			dots += `<span class="notion-chart-dot ` + class + `" style="left: ` + percent(left(index)) + `%; bottom: ` + percent(position) + `%" title="` + escape(name+": "+text) + `">`
			if c.config.Get("show_data_labels").Bool() && len(c.series) == 1 {
				dots += c.label(text, true)
			}
			dots += `</span>`
		}
		if len(points) < 2 {
			continue
		}
		path := c.path(points)
		if len(c.series) == 1 && !c.config.Get("hide_line_fill_area").Bool() {
			zero := percent(100 - c.position(0))
			paths += `<path class="notion-chart-fill ` + class + `" d="` + path + ` L` + percent(points[len(points)-1][0]) + ` ` + zero + ` L` + percent(points[0][0]) + ` ` + zero + ` Z"/>`
		}
		paths += `<path class="notion-chart-stroke ` + class + `" d="` + path + `"/>`
	}
	step := max(1, (count+maxLabels-1)/maxLabels)
	for index := 0; index < count; index += step {
		labels += `<span class="notion-chart-label" style="left: ` + percent(left(index)) + `%">` + escape(c.categories[index].label) + `</span>`
	}
	return `<div class="notion-chart-plot" aria-hidden="true">` + c.axis() + `<div class="notion-chart-area">` + c.lines() + `<svg viewBox="0 0 100 100" preserveAspectRatio="none">` + paths + `</svg>` + dots + `</div><div class="notion-chart-labels">` + labels + `</div></div>`
}

func (c *chart) path(points [][2]float64) string {
	path := ""
	for index, point := range points {
		position := percent(point[0]) + " " + percent(point[1])
		switch {
		case index == 0:
			path = "M" + position
		case c.config.Get("smooth_line").Bool():
			// Level at every point, so the curve never exceeds the values.
			previous := points[index-1]
			middle := percent((previous[0] + point[0]) / 2)
			path += " C" + middle + " " + percent(previous[1]) + " " + middle + " " + percent(point[1]) + " " + position
		default:
			path += " L" + position
		}
	}
	return path
}

func (c *chart) legend() string {
	if len(c.series) < 2 || c.config.Get("legend_position").String() == "off" {
		return ""
	}
	html := `<ul class="notion-chart-legend" aria-hidden="true">`
	for _, one := range c.series {
		html += `<li class="` + colorClass(one.color) + `">` + escape(one.label) + `</li>`
	}
	return html + `</ul>`
}

// numbers shows what the chart is made of.
func (c *chart) numbers() string {
	axis := c.config.Get("x_axis", "property_id").Or(c.config.Get("x_axis_property_id").String())
	head := `<tr><th scope="col">` + escape(c.find(axis)) + `</th>`
	for _, one := range c.series {
		head += `<th scope="col">` + escape(one.label) + `</th>`
	}
	body := ""
	for _, entry := range c.categories {
		body += `<tr><th scope="row">` + escape(entry.label) + `</th>`
		for _, number := range entry.values {
			body += `<td>` + escape(c.format(number, "y_axis")) + `</td>`
		}
		body += `</tr>`
	}
	return `<details class="notion-chart-data"><summary>` + escape(c.language.text("Show data")) + `</summary><div class="notion-table-wrap"><table class="notion-table"><thead>` + head + `</tr></thead><tbody>` + body + `</tbody></table></div></details>`
}

// ---------- Scale

func (c *chart) isBeside() bool {
	return c.config.Get("group_style").String() == "side_by_side" && len(c.series) > 1
}

func (c *chart) isPercent() bool {
	return c.config.Get("group_style").String() == "percent" && len(c.series) > 1 && c.kind != "line"
}

// setScale puts the ends of the value axis on round numbers.
func (c *chart) setScale() {
	if c.isPercent() {
		c.high = 100
		return
	}
	low, high := 0.0, 0.0
	include := func(number float64) { low, high = min(low, number), max(high, number) }
	for _, line := range c.config.Get("reference_lines").Field("value") {
		include(line.Float())
	}
	for _, entry := range c.categories {
		positive, negative := 0.0, 0.0
		for _, number := range entry.values {
			if number == nil {
				continue
			}
			if c.kind == "line" || c.isBeside() {
				include(*number)
			} else if *number > 0 {
				positive += *number
			} else {
				negative += *number
			}
		}
		include(positive)
		include(negative)
	}
	step := scaleStep(high - low)
	c.low, c.high = step*math.Floor(low/step), step*math.Ceil(high/step)
	if limit := c.config.Get("y_axis_min"); limit.IsSet() {
		c.low = limit.Float()
	}
	if limit := c.config.Get("y_axis_max"); limit.IsSet() {
		c.high = limit.Float()
	}
	if c.high <= c.low {
		c.high = c.low + 1
	}
}

func scaleStep(span float64) float64 {
	if span <= 0 {
		return 1
	}
	power := math.Pow(10, math.Floor(math.Log10(span/4)))
	for _, unit := range []float64{1, 2, 2.5, 5} {
		if unit*power*4 >= span {
			return unit * power
		}
	}
	return 10 * power
}

// position is the distance of a value from the lower end, in percent.
func (c *chart) position(number float64) float64 {
	return max(0, min(100, 100*(number-c.low)/(c.high-c.low)))
}

func (c *chart) ticks() []float64 {
	step := scaleStep(c.high - c.low)
	var ticks []float64
	for number := step * math.Ceil(c.low/step); number <= c.high+step/1000; number += step {
		ticks = append(ticks, round(number, 6))
	}
	return ticks
}

func (c *chart) axis() string {
	html := `<div class="notion-chart-axis">`
	for _, tick := range c.ticks() {
		text := c.y(tick)
		if c.isPercent() {
			text = value.Number(tick) + "%"
		}
		html += `<span style="bottom: ` + percent(c.position(tick)) + `%">` + escape(text) + `</span>`
	}
	return html + `</div>`
}

// lines are the grid and the reference lines.
func (c *chart) lines() string {
	html := ""
	if grid := c.config.Get("grid_lines").String(); grid != "none" && grid != "vertical" {
		for _, tick := range c.ticks() {
			html += `<i class="notion-chart-grid" style="bottom: ` + percent(c.position(tick)) + `%"></i>`
		}
	}
	for _, line := range c.config.Get("reference_lines").List() {
		class := "notion-chart-reference"
		if line.Get("dash_style").String() == "solid" {
			class += " is-solid"
		}
		html += `<i class="` + class + `" style="bottom: ` + percent(c.position(line.Get("value").Float())) + `%"><span>` + escape(strings.TrimSpace(line.Get("label").String()+" "+c.y(line.Get("value").Float()))) + `</span></i>`
	}
	return html
}
