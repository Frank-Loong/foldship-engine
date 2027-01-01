package render

import (
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Frank-Loong/foldship-engine/internal/value"
)

const (
	maxMonths = 36  // Only the latest months are shown when there are more.
	maxDays   = 366 // Longest entry of a calendar.
	minTick   = 70
	maxWidth  = 6000
)

// Pixels per day by zoom level.
var zooms = map[string]float64{"hours": 90, "day": 60, "week": 30, "bi_week": 18, "month": 10, "quarter": 4, "year": 1.6, "5_years": 0.5}

type event struct {
	record     value.Value
	start, end time.Time
	text       string
}

// events gives the rows with a date in their order, and the rows without. end names the property with the end; without one, start has both.
func (v *view) events(start, end string) (events []event, undated []value.Value) {
	zone := v.options.Zone
	for _, record := range v.records {
		first, until := DateRange(record.Get("properties", start))
		if end != "" {
			a, b := DateRange(record.Get("properties", end))
			until = max(a, b)
		}
		from, ok := ParseDate(first, zone)
		if !ok {
			undated = append(undated, record)
			continue
		}
		final := until
		if final == "" {
			final = first
		}
		to, ok := ParseDate(final, zone)
		if !ok {
			to = from
		}
		lastSecond := func(date time.Time) time.Time { return date.AddDate(0, 0, 1).Add(-time.Second) }
		if !strings.Contains(final, "T") {
			to = lastSecond(to) // The last day counts as a whole.
		}
		if midnight(from).Equal(midnight(to)) {
			from = midnight(from)
			to = lastSecond(from)
		}
		if to.Before(from) {
			to = from
		}
		if until == first {
			until = ""
		}
		text := v.dateRange(value.Object("start", first, "end", until), value.Value{})
		events = append(events, event{record, from, to, text})
	}
	slices.SortStableFunc(events, func(a, b event) int { return a.start.Compare(b.start) })
	return events, undated
}

func (v *view) undated(records []value.Value, except ...string) string {
	if len(records) == 0 {
		return ""
	}
	html := `<details class="notion-group"><summary>` + escape(v.language.text("No date")) + ` <span class="notion-group-count">` + strconv.Itoa(len(records)) + `</span></summary><ul class="notion-database-list-items">`
	for _, record := range records {
		html += `<li>` + v.card(record, except...) + `</li>`
	}
	return html + `</ul></details>`
}

func (v *view) dateProperties() (start, end string) {
	start = v.find(v.config.Get("date_property_id").String())
	if start == "" {
		start = v.first("date", "created_time")
	}
	return start, v.find(v.config.Get("end_date_property_id").String())
}

// calendar has a table for each month. The script of the page shows one at a time.
func (v *view) calendar() string {
	start, end := v.dateProperties()
	events, undated := v.events(start, "")
	months := map[string]map[int]string{}
	for _, event := range events {
		day := event.start
		card := v.card(event.record, start, end)
		for number := 0; number <= min(maxDays, daysBetween(event.start, event.end)); number++ {
			month := day.Format("2006-01")
			if months[month] == nil {
				months[month] = map[int]string{}
			}
			class := "notion-calendar-item"
			if number > 0 && day.Day() != 1 {
				class += " is-continued"
			}
			months[month][day.Day()] += `<li class="` + class + `">` + card + `</li>`
			day = day.AddDate(0, 0, 1)
		}
	}
	var names []string
	for name := range months {
		names = append(names, name)
	}
	sort.Strings(names)
	html := ""
	for _, name := range names[max(0, len(names)-maxMonths):] {
		first, _ := time.ParseInLocation("2006-01", name, v.options.Zone)
		html += v.month(first, months[name])
	}
	if html != "" {
		html = `<div class="notion-calendar">` + html + `</div>`
	}
	return html + v.undated(undated, start, end)
}

// month draws one month. items has the entries of each day.
func (v *view) month(first time.Time, items map[int]string) string {
	hasWeekends := !v.config.Get("show_weekends").IsSet() || v.config.Get("show_weekends").Bool()
	weekStart := int(v.options.WeekStart)
	var columns []int
	head := ""
	for day := weekStart; day < weekStart+7; day++ {
		if weekday := day % 7; hasWeekends || (weekday != 0 && weekday != 6) {
			columns = append(columns, weekday)
			head += `<th scope="col">` + escape(v.language.Days[weekday]) + `</th>`
		}
	}
	rows := ""
	length := first.AddDate(0, 1, -1).Day()
	offset := (int(first.Weekday()) - weekStart + 7) % 7
	for day := 1 - offset; day <= length; day += 7 {
		rows += "<tr>"
		for _, weekday := range columns {
			number := day + (weekday-weekStart+7)%7
			if number < 1 || number > length {
				rows += `<td class="is-outside"></td>`
				continue
			}
			rows += `<td><time datetime="` + first.AddDate(0, 0, number-1).Format(time.DateOnly) + `">` + strconv.Itoa(number) + `</time>`
			if items[number] != "" {
				rows += `<ul>` + items[number] + `</ul>`
			}
			rows += `</td>`
		}
		rows += "</tr>"
	}
	return `<table class="notion-calendar-month" data-month="` + first.Format("2006-01") + `"><caption>` + escape(v.language.format(v.language.text("F Y"), first)) + `</caption><thead><tr>` + head + `</tr></thead><tbody>` + rows + `</tbody></table>`
}

func (v *view) timeline() string {
	start, end := v.dateProperties()
	events, undated := v.events(start, end)
	if len(events) == 0 {
		return v.undated(undated, start, end)
	}
	first, last := events[0].start, events[0].end
	for _, event := range events {
		if event.end.After(last) {
			last = event.end
		}
	}
	first, last = midnight(first), midnight(last).AddDate(0, 0, 1)
	days := float64(max(1, daysBetween(first, last)))
	scale, isKnown := zooms[v.config.Get("preference", "zoom_level").String()]
	if !isKnown {
		scale = max(0.5, min(60, 900/days))
	}
	width := min(maxWidth, days*scale)
	left := func(date time.Time) float64 {
		return round(100*date.Sub(first).Seconds()/last.Sub(first).Seconds(), 3)
	}
	colored := ""
	if v.config.Get("color_by").Bool() {
		colored = v.first("status", "select")
	}

	bars := ""
	for _, event := range events {
		option := event.record.Get("properties", colored)
		color := option.Get(option.Get("type").String(), "color").Or("default")
		bars += `<li><div class="notion-timeline-bar notion-tag-` + escape(color) + `" style="left: ` + value.Number(left(event.start)) + `%; width: ` + value.Number(left(event.end)-left(event.start)) + `%">` +
			v.card(event.record, start, end) + `<span class="notion-timeline-date">` + escape(event.text) + `</span></div></li>`
	}
	return `<div class="notion-timeline"><div class="notion-timeline-canvas" style="min-width: ` + rounded(width, 0) + `px"><div class="notion-timeline-scale" aria-hidden="true">` + v.scale(first, last, width/days, left) + `</div><ul>` + bars + `</ul></div></div>` + v.undated(undated, start, end)
}

// scale draws the days, weeks, months or years above a timeline.
func (v *view) scale(first, last time.Time, pixels float64, left func(time.Time) float64) string {
	date, layout := first, "n/j"
	next := func(date time.Time) time.Time { return date.AddDate(0, 0, 1) }
	switch {
	case pixels >= minTick:
	case 7*pixels >= minTick:
		date = first.AddDate(0, 0, -(int(first.Weekday())+6)%7)
		next = func(date time.Time) time.Time { return date.AddDate(0, 0, 7) }
	case 30.4*pixels >= minTick:
		date, layout = first.AddDate(0, 0, 1-first.Day()), v.language.text("M Y")
		next = func(date time.Time) time.Time { return date.AddDate(0, 1, 0) }
	default:
		date, layout = first.AddDate(0, 0, 1-first.YearDay()), "Y"
		next = func(date time.Time) time.Time { return date.AddDate(1, 0, 0) }
	}
	html := ""
	for ; date.Before(last); date = next(date) {
		html += `<span style="left: ` + value.Number(math.Max(0, left(date))) + `%">` + escape(v.language.format(layout, date)) + `</span>`
	}
	return html
}
