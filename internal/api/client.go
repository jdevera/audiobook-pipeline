package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/chapters"
	"github.com/jdevera/audiobook-pipeline/internal/check"
	"github.com/jdevera/audiobook-pipeline/internal/service"
)

type clientService struct {
	base, actor, name string
	http              *http.Client
}
type clipRequest struct {
	ID   string
	Mark int
	At   *float64
}

func (c *clientService) SuggestChapters(ctx context.Context, id string, feedback chapters.Feedback) (chapters.Advice, error) {
	var advice chapters.Advice
	err := c.call(ctx, "chapters/suggest", struct {
		ID       string
		Feedback chapters.Feedback
	}{id, feedback}, &advice)
	return advice, err
}

func (c *clientService) Clip(ctx context.Context, id string, mark int) ([]byte, error) {
	var data []byte
	err := c.call(ctx, "clip", clipRequest{ID: id, Mark: mark}, &data)
	return data, err
}

func (c *clientService) ClipAt(ctx context.Context, id string, at float64) ([]byte, error) {
	var data []byte
	err := c.call(ctx, "clip", clipRequest{ID: id, At: &at}, &data)
	return data, err
}

func NewClient(baseURL, actor string) service.Service {
	return NewNamedClient(baseURL, baseURL, actor)
}
func NewNamedClient(name, baseURL, actor string) service.Service {
	return &clientService{strings.TrimRight(baseURL, "/"), actor, name, &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (c *clientService) noAnswer(change bool) error {
	msg := "No answer from " + c.name + "."
	if change {
		msg += " The change may have been made: check with abp ls."
	}
	return &service.Error{Code: "internal", Message: msg}
}

func (c *clientService) call(ctx context.Context, path string, input, out any) error {
	timeout := 10 * time.Second
	if path == "chapters/suggest" {
		timeout = 65 * time.Second
		copyClient := *c.http
		copyClient.Timeout = timeout
		copyService := *c
		copyService.http = &copyClient
		c = &copyService
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	method := http.MethodGet
	var data []byte
	if input != nil {
		method = http.MethodPost
		var err error
		data, err = json.Marshal(input)
		if err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+prefix+path, bytes.NewReader(data)) // #nosec G704 -- The caller selects the server URL.
	if err != nil {
		return err
	}
	req.Header.Set("Abp-Actor", c.actor)
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	var connected atomic.Bool
	trace := &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { connected.Store(true) }}
	req = req.WithContext(httptrace.WithClientTrace(ctx, trace))
	resp, err := c.http.Do(req) // #nosec G704 -- The caller selects the server URL.
	if err != nil {
		if !connected.Load() {
			return &service.Error{Code: "internal", Message: fmt.Sprintf("Can't reach %s (%s).", c.name, c.base)}
		}
		return c.noAnswer(input != nil)
	}
	defer func() { _ = resp.Body.Close() }()
	v := resp.Header.Get("Abp-Api")
	if v != version {
		n, err := strconv.Atoi(v)
		if err != nil {
			return errors.New("missing or invalid Abp-Api version")
		}
		older := "server"
		if n > 1 {
			older = "client"
		}
		return fmt.Errorf("API version mismatch: %s is older", older)
	}
	if resp.StatusCode != 200 {
		var e service.Error
		if err = json.NewDecoder(resp.Body).Decode(&e); err == nil {
			return &e
		}
	} else {
		err = json.NewDecoder(resp.Body).Decode(out)
	}
	if err != nil {
		return c.noAnswer(input != nil)
	}
	return err
}
func (c *clientService) Add(ctx context.Context, r service.AddRequest) (book.Book, error) {
	var b book.Book
	err := c.call(ctx, "add", r, &b)
	return b, err
}
func (c *clientService) WorkerActive(ctx context.Context) (bool, error) {
	var active bool
	err := c.call(ctx, "worker", nil, &active)
	return active, err
}
func (c *clientService) List(ctx context.Context, all bool) ([]service.Summary, error) {
	var v []service.Summary
	err := c.call(ctx, "books?all="+strconv.FormatBool(all), nil, &v)
	return v, err
}
func (c *clientService) Show(ctx context.Context, ref string) (service.Detail, error) {
	var v service.Detail
	err := c.call(ctx, "books/"+url.PathEscape(ref), nil, &v)
	return v, err
}
func (c *clientService) Resolve(ctx context.Context, ref string) (book.Book, error) {
	var b book.Book
	err := c.call(ctx, "resolve?ref="+url.QueryEscape(ref), nil, &b)
	return b, err
}
func (c *clientService) Approve(ctx context.Context, id string, s book.Stage) error {
	return c.call(ctx, "approve", action{id, s}, &struct{}{})
}
func (c *clientService) Pause(ctx context.Context, id string, s book.Stage) error {
	return c.call(ctx, "pause", action{id, s}, &struct{}{})
}
func (c *clientService) Resume(ctx context.Context, id string) error {
	return c.call(ctx, "resume", action{ID: id}, &struct{}{})
}
func (c *clientService) RunFrom(ctx context.Context, id string, s book.Stage) error {
	return c.call(ctx, "run", action{id, s}, &struct{}{})
}
func (c *clientService) Cancel(ctx context.Context, id string) error {
	return c.call(ctx, "cancel", action{ID: id}, &struct{}{})
}
func (c *clientService) Set(ctx context.Context, id, field, value string) error {
	return c.call(ctx, "set", correction{id, field, value}, &struct{}{})
}
func (c *clientService) Chapters(ctx context.Context, id string) (string, error) {
	var text string
	err := c.call(ctx, "chapters/"+url.PathEscape(id), nil, &text)
	return text, err
}
func (c *clientService) SetChapters(ctx context.Context, id, text string) error {
	return c.call(ctx, "chapters", correction{ID: id, Value: text}, &struct{}{})
}
func (c *clientService) SetCover(ctx context.Context, id string, data []byte) error {
	if len(data) > service.MaxCover {
		return &service.Error{Code: "refused", Message: "cover exceeds 20 MB"}
	}
	res, err := c.transfer(ctx, "cover/"+url.PathEscape(id), bytes.NewReader(data))
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	var answer struct{}
	return json.NewDecoder(res.Body).Decode(&answer)
}
func (c *clientService) Cover(ctx context.Context, id string) ([]byte, error) {
	var data []byte
	err := c.call(ctx, "cover/"+url.PathEscape(id), nil, &data)
	return data, err
}

func (c *clientService) EditionCover(ctx context.Context, id string, number int) ([]byte, error) {
	var data []byte
	err := c.call(ctx, "cover/"+url.PathEscape(id)+"/"+strconv.Itoa(number), nil, &data)
	return data, err
}

func (c *clientService) LibraryJSON(ctx context.Context, id string) ([]byte, error) {
	var data []byte
	err := c.call(ctx, "library/"+url.PathEscape(id)+"/metadata", nil, &data)
	return data, err
}
func (c *clientService) Library(ctx context.Context) ([]service.LibraryBook, error) {
	var list []service.LibraryBook
	err := c.call(ctx, "library", nil, &list)
	return list, err
}

func (c *clientService) Check(ctx context.Context, ref string, quick bool) (check.Report, error) {
	var report check.Report
	err := c.call(ctx, "check?ref="+url.QueryEscape(ref)+"&quick="+strconv.FormatBool(quick), nil, &report)
	return report, err
}
func (c *clientService) LastCheck(ctx context.Context) (check.Report, error) {
	var report check.Report
	err := c.call(ctx, "check/last", nil, &report)
	return report, err
}
