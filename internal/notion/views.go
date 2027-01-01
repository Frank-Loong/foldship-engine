package notion

import (
	"context"
	"net/url"

	"github.com/Frank-Loong/foldship-engine/internal/value"
)

// Snapshot is a view of a database with the rows it shows.
type Snapshot struct {
	View    value.Value
	Records []value.Value
	// Widgets are the views of a dashboard by ID.
	Widgets map[string]Snapshot
	// Properties of the source, if it can be another one than that of the database.
	Properties value.Value
}

// The answers to a form are not for the readers of a page; the others have no rows of their own.
func isRowless(view value.Value) bool {
	switch view.Get("type").String() {
	case "form", "custom", "dashboard":
		return true
	}
	return false
}

// Views reads a database exactly as its views show it: all of them, or the first one.
func (c *Client) Views(ctx context.Context, database string, all bool) ([]Snapshot, error) {
	answer, err := c.get(ctx, "views?database_id="+url.QueryEscape(database))
	if err != nil {
		return nil, err
	}
	ids := answer.Get("results").Field("id")
	limit := 1
	if all {
		limit = maxViews
	}
	ids = ids[:min(len(ids), limit)]
	found := make([]*Snapshot, len(ids))
	err = parallel(ids, func(index int, id value.Value) error {
		view, err := c.get(ctx, "views/"+url.PathEscape(id.String()))
		if err != nil {
			return err
		}
		if !view.Get("data_source_id").Bool() && !isRowless(view) {
			return nil
		}
		snapshot, err := c.snapshot(ctx, view)
		found[index] = &snapshot
		return err
	})
	if err != nil {
		return nil, err
	}
	var snapshots []Snapshot
	for _, snapshot := range found {
		if snapshot != nil {
			snapshots = append(snapshots, *snapshot)
		}
	}
	return snapshots, nil
}

func (c *Client) snapshot(ctx context.Context, view value.Value) (Snapshot, error) {
	snapshot := Snapshot{View: view, Widgets: map[string]Snapshot{}}
	if view.Get("type").String() == "dashboard" && !view.Get("dashboard_view_id").Bool() {
		var ids []value.Value
		for _, row := range view.Get("configuration", "rows").List() {
			ids = append(ids, row.Get("widgets").Field("view_id")...)
		}
		widgets := make([]Snapshot, len(ids))
		err := parallel(ids, func(index int, id value.Value) error {
			widget, err := c.get(ctx, "views/"+url.PathEscape(id.String()))
			if err != nil {
				return err
			}
			if widgets[index], err = c.snapshot(ctx, widget); err != nil {
				return err
			}
			// A widget may show another data source than the rest of the database.
			widgets[index].Properties, err = c.schema(ctx, widget.Get("data_source_id").String())
			return err
		})
		if err != nil {
			return snapshot, err
		}
		for index, id := range ids {
			snapshot.Widgets[id.String()] = widgets[index]
		}
	}
	if isRowless(view) || !view.Get("data_source_id").Bool() {
		return snapshot, nil
	}
	body := value.Object("page_size", 100)
	if filter := viewFilter(view); filter.Bool() {
		body = body.With("filter", filter)
	}
	if view.Get("sorts").Bool() {
		body = body.With("sorts", view.Get("sorts"))
	}
	records, _, err := pages(func(cursor string) (value.Value, error) {
		if cursor != "" {
			body = body.With("start_cursor", value.Of(cursor))
		}
		return c.post(ctx, "data_sources/"+url.PathEscape(view.Get("data_source_id").String())+"/query", body)
	})
	snapshot.Records = records
	return snapshot, err
}

// viewFilter joins the filter of a view with its quick filters. Notion accepts "and" and "or" only two levels deep.
func viewFilter(view value.Value) value.Value {
	filter := view.Get("filter")
	var quick []value.Value
	for _, property := range view.Get("quick_filters").Keys() {
		condition := view.Get("quick_filters", property)
		if condition.Bool() {
			joined := value.Object("property", property)
			for _, key := range condition.Keys() {
				joined = joined.With(key, condition.Get(key))
			}
			quick = append(quick, joined)
		}
	}
	if len(quick) > 0 && filter.Get("or").IsSet() {
		var choices []value.Value
		for _, choice := range filter.Get("or").List() {
			parts := []value.Value{choice}
			if choice.Get("and").IsSet() {
				parts = choice.Get("and").List()
			}
			choices = append(choices, value.Object("and", append(append([]value.Value{}, parts...), quick...)))
		}
		return value.Object("or", choices)
	}
	var all []value.Value
	if filter.Get("and").IsSet() {
		all = append(all, filter.Get("and").List()...)
	} else if filter.Bool() {
		all = append(all, filter)
	}
	all = append(all, quick...)
	switch len(all) {
	case 0:
		return value.Value{}
	case 1:
		return all[0]
	}
	return value.Object("and", all)
}
