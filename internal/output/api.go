package output

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"time"

	"github.com/Frank-Loong/foldship-engine/internal/value"
)

// server sends requests to the API of a site.
type server struct {
	name      string
	client    *http.Client
	authorize func(*http.Request)
}

// refusal is an answer other than success.
type refusal struct {
	status  int
	message string
}

func (r *refusal) Error() string { return r.message }

func statusOf(err error) int {
	if refused, ok := err.(*refusal); ok {
		return refused.status
	}
	return 0
}

func newServer(name string, authorize func(*http.Request)) *server {
	return &server{name: name, authorize: authorize, client: &http.Client{
		Timeout: 5 * time.Minute, // WordPress downloads the files of a page before it answers.
		// A redirect would turn the request into another one, and take the key elsewhere.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// call sends JSON. It tries again if the server is busy, but not if it may have done the work already.
func (s *server) call(ctx context.Context, method, address string, body any) (value.Value, error) {
	var data []byte
	if body != nil {
		var err error
		if data, err = json.Marshal(body); err != nil {
			return value.Value{}, err
		}
	}
	return s.send(ctx, method, address, "application/json", data)
}

func (s *server) send(ctx context.Context, method, address, kind string, data []byte) (value.Value, error) {
	for attempt := 1; ; attempt++ {
		answer, err := s.once(ctx, method, address, kind, data)
		status := statusOf(err)
		isBusy := status == http.StatusTooManyRequests || status == http.StatusServiceUnavailable
		if err == nil || !isBusy || attempt == 4 {
			return answer, err
		}
		select {
		case <-ctx.Done():
			return answer, ctx.Err()
		case <-time.After(time.Duration((1 + rand.Float64()) * float64(time.Second) * float64(int(1)<<attempt))):
		}
	}
}

func (s *server) once(ctx context.Context, method, address, kind string, data []byte) (value.Value, error) {
	request, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(data))
	if err != nil {
		return value.Value{}, err
	}
	if len(data) > 0 {
		request.Header.Set("Content-Type", kind)
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "foldship-engine")
	s.authorize(request)
	response, err := s.client.Do(request)
	if err != nil {
		if problem, ok := err.(*url.Error); ok {
			err = problem.Err
		}
		return value.Value{}, fmt.Errorf("cannot reach %s: %w", s.name, err)
	}
	defer func() { _ = response.Body.Close() }()
	text, err := io.ReadAll(io.LimitReader(response.Body, 32<<20))
	if err != nil {
		return value.Value{}, fmt.Errorf("cannot read the answer of %s: %w", s.name, err)
	}
	answer, problem := value.Parse(text)
	if response.StatusCode >= 200 && response.StatusCode < 300 {
		if problem != nil && len(bytes.TrimSpace(text)) > 0 {
			return answer, fmt.Errorf("the answer of %s cannot be read; is the address right?", s.name)
		}
		return answer, nil
	}
	message := answer.Get("message").String()
	for _, entry := range answer.Get("errors").List() {
		message = entry.Get("context").Or(entry.Get("message").String())
	}
	if response.StatusCode >= 300 && response.StatusCode < 400 {
		message = "it redirects to " + response.Header.Get("Location") + "; use that address"
	}
	if message == "" {
		message = http.StatusText(response.StatusCode)
	}
	return value.Value{}, &refusal{response.StatusCode, fmt.Sprintf("%s answered %d: %s", s.name, response.StatusCode, message)}
}
