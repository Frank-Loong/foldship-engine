// Package notion reads pages, blocks, databases and their views.
//
// A call either returns the complete answer or an error, so that nobody publishes half a page.
package notion

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Frank-Loong/foldship-engine/internal/value"
)

const (
	defaultBase = "https://api.notion.com/v1/"
	oldVersion  = "2022-06-28"
	// Databases with several sources, and views.
	newVersion   = "2026-03-11"
	attempts     = 5
	maxWait      = time.Minute
	maxViews     = 20
	maxPreviews  = 100
	maxAnswer    = 64 << 20
	requestRate  = 3 // Notion allows three requests per second on average, with short bursts.
	requestBurst = 6
)

// Error is an answer other than success.
type Error struct {
	Status  int
	Message string
	sources bool // The database has several data sources, which old versions of the API refuse.
}

func (e *Error) Error() string {
	if e.Status == 0 {
		return "cannot reach Notion: " + e.Message
	}
	return fmt.Sprintf("Notion answered %d: %s", e.Status, e.Message)
}

func (e *Error) isTemporary() bool {
	return e.Status == 0 || e.Status == http.StatusTooManyRequests || e.Status == http.StatusConflict || e.Status >= 500
}

// IsInaccessible tells whether something is gone or not shared with the integration. Notion does not say which.
func IsInaccessible(err error) bool {
	var answer *Error
	return errors.As(err, &answer) && (answer.Status == http.StatusNotFound || answer.Status == http.StatusForbidden)
}

// IsDown tells whether Notion itself has a problem that goes on despite several attempts.
func IsDown(err error) bool {
	var answer *Error
	return errors.As(err, &answer) && (answer.isTemporary() || answer.Status == http.StatusUnauthorized)
}

func status(err error) int {
	var answer *Error
	if errors.As(err, &answer) {
		return answer.Status
	}
	return -1
}

// IsWrongKind tells whether an ID belongs to something else, for example to a page instead of a database.
func IsWrongKind(err error) bool { return status(err) == http.StatusBadRequest }

// Client talks to Notion with one key.
type Client struct {
	// HTTP sends the requests. It must not follow redirects, which would take the key elsewhere.
	HTTP *http.Client
	// Base is the address of the API. Tests change it.
	Base string
	// Rate is the number of requests per second.
	Rate float64

	key      string
	slots    chan struct{}
	pace     sync.Mutex
	tokens   float64
	refilled time.Time
	requests int

	schemas sync.Map // Properties by data source: the parts of a dashboard share them.
}

// New makes a client.
func New(key string) *Client {
	return &Client{
		HTTP: &http.Client{
			Timeout:       45 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		Base:   defaultBase,
		Rate:   requestRate,
		key:    key,
		slots:  make(chan struct{}, 5),
		tokens: requestBurst,
	}
}

// Requests counts what has been sent so far.
func (c *Client) Requests() int {
	c.pace.Lock()
	defer c.pace.Unlock()
	return c.requests
}

// wait spreads the requests, so that Notion does not have to refuse any.
func (c *Client) wait(ctx context.Context) error {
	c.pace.Lock()
	now := time.Now()
	if !c.refilled.IsZero() {
		c.tokens = math.Min(requestBurst, c.tokens+now.Sub(c.refilled).Seconds()*c.Rate)
	}
	c.refilled = now
	c.tokens--
	c.requests++
	delay := time.Duration(math.Max(0, -c.tokens/c.Rate) * float64(time.Second))
	c.pace.Unlock()
	return sleep(ctx, delay)
}

func sleep(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (c *Client) get(ctx context.Context, path string) (value.Value, error) {
	return c.send(ctx, http.MethodGet, path, value.Value{}, "")
}

func (c *Client) post(ctx context.Context, path string, body value.Value) (value.Value, error) {
	return c.send(ctx, http.MethodPost, path, body, "")
}

// send repeats a request that failed for a temporary reason. All of them only read, so that is always safe.
func (c *Client) send(ctx context.Context, method, path string, body value.Value, version string) (value.Value, error) {
	for attempt := 1; ; attempt++ {
		answer, pause, err := c.once(ctx, method, path, body, version)
		var failure *Error
		if err == nil || ctx.Err() != nil || attempt == attempts || !errors.As(err, &failure) || !failure.isTemporary() {
			return answer, err
		}
		if pause == 0 {
			pause = time.Duration((0.5 + rand.Float64()/4) * math.Pow(2, float64(attempt-1)) * float64(time.Second))
		}
		if err := sleep(ctx, min(pause, maxWait)); err != nil {
			return value.Value{}, err
		}
	}
}

func (c *Client) once(ctx context.Context, method, path string, body value.Value, version string) (answer value.Value, pause time.Duration, err error) {
	c.slots <- struct{}{}
	defer func() { <-c.slots }()
	if err := c.wait(ctx); err != nil {
		return answer, 0, err
	}
	var payload io.Reader
	if method != http.MethodGet {
		data, err := json.Marshal(body)
		if err != nil {
			return answer, 0, err
		}
		payload = bytes.NewReader(data)
	}
	request, err := http.NewRequestWithContext(ctx, method, c.Base+path, payload)
	if err != nil {
		return answer, 0, err
	}
	if version == "" {
		version = oldVersion
		if strings.HasPrefix(path, "views") || strings.HasPrefix(path, "data_sources") {
			version = newVersion
		}
	}
	request.Header.Set("Authorization", "Bearer "+c.key)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Notion-Version", version)
	response, err := c.HTTP.Do(request)
	if err != nil {
		return answer, 0, &Error{Message: err.Error()}
	}
	defer func() { _ = response.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(response.Body, maxAnswer))
	if err != nil {
		return answer, 0, &Error{Message: err.Error()}
	}
	answer, err = value.Parse(data)
	if response.StatusCode >= 200 && response.StatusCode < 300 {
		if err != nil || !answer.IsObject() {
			return answer, 0, &Error{Status: http.StatusBadGateway, Message: "the answer cannot be read"}
		}
		return answer, 0, nil
	}
	if seconds, err := strconv.ParseFloat(response.Header.Get("Retry-After"), 64); err == nil && seconds >= 0 {
		pause = max(time.Millisecond, time.Duration(seconds*float64(time.Second)))
	}
	message := answer.Get("message").Or(http.StatusText(response.StatusCode))
	return value.Value{}, pause, &Error{
		Status:  response.StatusCode,
		Message: message,
		sources: answer.Get("additional_data", "error_type").String() == "multiple_data_sources_for_database" || strings.Contains(message, "multiple data sources"),
	}
}

// parallel runs a task for each item and returns the first error in their order.
func parallel[T any](items []T, task func(index int, item T) error) error {
	failures := make([]error, len(items))
	var group sync.WaitGroup
	for index, item := range items {
		group.Go(func() { failures[index] = task(index, item) })
	}
	group.Wait()
	for _, err := range failures {
		if err != nil {
			return err
		}
	}
	return nil
}

// pages collects the results of a request that Notion answers in parts.
func pages(read func(cursor string) (value.Value, error)) ([]value.Value, value.Value, error) {
	var results []value.Value
	cursor := ""
	for {
		answer, err := read(cursor)
		if err != nil {
			return nil, answer, err
		}
		if !answer.Get("results").IsList() {
			return nil, answer, &Error{Status: http.StatusBadGateway, Message: "the list is incomplete"}
		}
		results = append(results, answer.Get("results").List()...)
		if !answer.Get("has_more").Bool() {
			return results, answer, nil
		}
		next := answer.Get("next_cursor").String()
		if next == "" || next == cursor {
			return nil, answer, &Error{Status: http.StatusBadGateway, Message: "the list does not continue"}
		}
		cursor = next
	}
}

// Page reads the properties of a page.
func (c *Client) Page(ctx context.Context, id string) (value.Value, error) {
	return c.get(ctx, "pages/"+id)
}

// Database reads the title and the properties of a database, those of all its sources together.
func (c *Client) Database(ctx context.Context, id string) (value.Value, error) {
	database, err := c.get(ctx, "databases/"+id)
	var failure *Error
	if err == nil || !errors.As(err, &failure) || !failure.sources {
		return database, err
	}
	database, err = c.send(ctx, http.MethodGet, "databases/"+id, value.Value{}, newVersion)
	if err != nil {
		return database, err
	}
	sources := database.Get("data_sources").Field("id")
	schemas := make([]value.Value, len(sources))
	err = parallel(sources, func(index int, source value.Value) error {
		schemas[index], err = c.schema(ctx, source.String())
		return err
	})
	all := value.Object()
	for _, schema := range schemas {
		for _, name := range schema.Keys() {
			if !all.Get(name).IsSet() {
				all = all.With(name, schema.Get(name))
			}
		}
	}
	return database.With("properties", all), err
}

func (c *Client) schema(ctx context.Context, source string) (value.Value, error) {
	if source == "" {
		return value.Object(), nil
	}
	if known, ok := c.schemas.Load(source); ok {
		return known.(value.Value), nil
	}
	answer, err := c.get(ctx, "data_sources/"+url.PathEscape(source))
	if err != nil {
		return answer, err
	}
	c.schemas.Store(source, answer.Get("properties"))
	return answer.Get("properties"), nil
}

// Rows lists every page of a database. A page edited meanwhile moves to the end instead of slipping through.
func (c *Client) Rows(ctx context.Context, database string) ([]value.Value, error) {
	rows, err := c.query(ctx, "databases/"+database+"/query")
	var failure *Error
	if err == nil || !errors.As(err, &failure) || !failure.sources {
		return rows, err
	}
	answer, err := c.send(ctx, http.MethodGet, "databases/"+database, value.Value{}, newVersion)
	if err != nil {
		return nil, err
	}
	rows = nil
	for _, source := range answer.Get("data_sources").Field("id") {
		part, err := c.query(ctx, "data_sources/"+source.String()+"/query")
		if err != nil {
			return nil, err
		}
		rows = append(rows, part...)
	}
	return rows, nil
}

func (c *Client) query(ctx context.Context, path string) ([]value.Value, error) {
	var rows []value.Value
	seen := map[string]int{}
	after := ""
	for {
		part, last, err := pages(func(cursor string) (value.Value, error) {
			body := value.Object("page_size", 100, "sorts", value.Of([]value.Value{value.Object("timestamp", "last_edited_time", "direction", "ascending")}))
			if after != "" {
				body = body.With("filter", value.Object("timestamp", "last_edited_time", "last_edited_time", value.Object("on_or_after", after)))
			}
			if cursor != "" {
				body = body.With("start_cursor", value.Of(cursor))
			}
			return c.post(ctx, path, body)
		})
		if err != nil {
			return nil, err
		}
		for _, row := range part {
			id := row.Get("id").String()
			if index, known := seen[id]; known {
				rows[index] = row
				continue
			}
			seen[id] = len(rows)
			rows = append(rows, row)
		}
		if last.Get("request_status", "type").String() != "incomplete" {
			return rows, nil
		}
		// Notion limits how many rows one query may walk through: go on from the last one.
		edited := ""
		if len(part) > 0 {
			edited = part[len(part)-1].Get("last_edited_time").String()
		}
		if edited == "" || edited == after {
			return nil, &Error{Status: http.StatusBadGateway, Message: "the database is too large to list all of its pages"}
		}
		after = edited
	}
}

// FirstImages finds the first picture on each page, for galleries that show it.
func (c *Client) FirstImages(ctx context.Context, ids []string) map[string]string {
	images := map[string]string{}
	var lock sync.Mutex
	_ = parallel(ids[:min(len(ids), maxPreviews)], func(_ int, id string) error {
		answer, err := c.get(ctx, "blocks/"+id+"/children?page_size=50")
		if err != nil {
			return nil // The card does without.
		}
		for _, block := range answer.Get("results").List() {
			if block.Get("type").String() == "image" {
				lock.Lock()
				defer lock.Unlock()
				images[id] = block.Get("image", block.Get("image", "type").String(), "url").String()
				break
			}
		}
		return nil
	})
	return images
}
