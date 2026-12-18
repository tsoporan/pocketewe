// Package shipped reads the Shipped tab's feed (--shipped-feed): what the
// node's owner merged today, yesterday and over 7 days, already grouped by
// the tool that serves it, plus a standup to copy. pocketewe only checks
// the feed's shape and passes it on; the grouping is the feed's.
package shipped

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// Limits on one fetch. A week of merges is a few tens of kilobytes.
const (
	MaxBody = 1 << 20
	Timeout = 5 * time.Second
)

// Feed is what a feed returns, and what GET /api/shipped passes on.
type Feed struct {
	// Fetched is when the feed last read its source, as a local time
	// ("2006-01-02T15:04") or RFC 3339; empty when unknown.
	Fetched string `json:"fetched"`
	// Error is the feed's own trouble, such as its source being down. With
	// periods it is shown above them.
	Error   string   `json:"error"`
	Periods []Period `json:"periods"`
	Standup string   `json:"standup"`
}

// Period is one of the tab's chips: today, yesterday or the week.
type Period struct {
	Key    string  `json:"key"`
	Label  string  `json:"label"`
	Count  int     `json:"count"`
	Groups []Group `json:"groups"`
}

// Group is a heading and its items, e.g. a plan and its pull requests.
type Group struct {
	Title string `json:"title"`
	Note  string `json:"note"`
	// Tone is "plan", "kind" or "reviewed"; the app draws any other as plain.
	Tone  string `json:"tone"`
	Items []Item `json:"items"`
}

// Item is one pull request.
type Item struct {
	Title string `json:"title"`
	Ref   string `json:"ref"`
	URL   string `json:"url"`
	At    string `json:"at"`
	Note  string `json:"note"`
}

// wire is Feed as sent: null strings and lists are allowed.
type wire struct {
	Fetched *string `json:"fetched"`
	Error   *string `json:"error"`
	Periods []struct {
		Key    string `json:"key"`
		Label  string `json:"label"`
		Count  int    `json:"count"`
		Groups []struct {
			Title string `json:"title"`
			Note  string `json:"note"`
			Tone  string `json:"tone"`
			Items []struct {
				Title string  `json:"title"`
				Ref   string  `json:"ref"`
				URL   string  `json:"url"`
				At    string  `json:"at"`
				Note  *string `json:"note"`
			} `json:"items"`
		} `json:"groups"`
	} `json:"periods"`
	Standup *string `json:"standup"`
}

// ErrUnreachable is a feed that didn't answer, or answered with an HTTP error.
var ErrUnreachable = errors.New("unreachable")

// ErrInvalid is a feed whose answer isn't a Shipped feed.
var ErrInvalid = errors.New("not a Shipped feed")

// CheckURL checks a --shipped-feed value: an absolute http or https URL.
func CheckURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("%q: want an http or https URL", raw)
	}
	if u.User != nil {
		return nil, fmt.Errorf("%q: no user or password in the URL", raw)
	}
	return u, nil
}

// Client fetches one feed.
type Client struct {
	url  string
	http *http.Client
}

// NewClient returns a client for the feed at u (from CheckURL). It follows
// no redirects: the owner named the URL.
func NewClient(u *url.URL) *Client {
	return &Client{url: u.String(), http: &http.Client{
		Timeout:       Timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// Host is the feed's host and port, for the app's "From …" line.
func (c *Client) Host() string {
	u, _ := url.Parse(c.url)
	return u.Host
}

// Fetch reads and checks the feed. Its errors wrap ErrUnreachable or
// ErrInvalid.
func (c *Client) Fetch(ctx context.Context) (Feed, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url, nil)
	if err != nil {
		return Feed{}, fmt.Errorf("%w: %v", ErrUnreachable, err)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return Feed{}, fmt.Errorf("%w: %v", ErrUnreachable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Feed{}, fmt.Errorf("%w: HTTP %d", ErrUnreachable, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxBody+1))
	if err != nil {
		return Feed{}, fmt.Errorf("%w: %v", ErrUnreachable, err)
	}
	if len(body) > MaxBody {
		return Feed{}, fmt.Errorf("%w: over %d bytes", ErrInvalid, MaxBody)
	}
	return Parse(body)
}

// Parse checks a feed's JSON and returns it with nulls made empty.
func Parse(body []byte) (Feed, error) {
	var w wire
	if err := json.Unmarshal(body, &w); err != nil {
		return Feed{}, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	f := Feed{Periods: []Period{}}
	if w.Fetched != nil && *w.Fetched != "" {
		if !validTime(*w.Fetched) {
			return Feed{}, fmt.Errorf("%w: fetched %q isn't a time", ErrInvalid, *w.Fetched)
		}
		f.Fetched = *w.Fetched
	}
	if w.Error != nil {
		f.Error = *w.Error
	}
	if w.Standup != nil {
		f.Standup = *w.Standup
	}
	if len(w.Periods) == 0 && f.Error == "" {
		return Feed{}, fmt.Errorf("%w: no periods and no error", ErrInvalid)
	}
	seen := map[string]bool{}
	for _, wp := range w.Periods {
		if wp.Key == "" || wp.Label == "" || wp.Count < 0 || seen[wp.Key] {
			return Feed{}, fmt.Errorf("%w: a period needs a unique key, a label and a count", ErrInvalid)
		}
		seen[wp.Key] = true
		p := Period{Key: wp.Key, Label: wp.Label, Count: wp.Count, Groups: []Group{}}
		for _, wg := range wp.Groups {
			if wg.Title == "" {
				return Feed{}, fmt.Errorf("%w: a group in %q has no title", ErrInvalid, wp.Key)
			}
			g := Group{Title: wg.Title, Note: wg.Note, Tone: wg.Tone, Items: []Item{}}
			for _, wi := range wg.Items {
				if wi.Title == "" || wi.Ref == "" {
					return Feed{}, fmt.Errorf("%w: an item in %q has no title or ref", ErrInvalid, wg.Title)
				}
				// The URL becomes a link on the phone: only http(s), never javascript: or data:.
				if wi.URL != "" {
					if u, err := url.Parse(wi.URL); err != nil || (u.Scheme != "http" && u.Scheme != "https") {
						return Feed{}, fmt.Errorf("%w: %s's url isn't http or https", ErrInvalid, wi.Ref)
					}
				}
				if !validTime(wi.At) {
					return Feed{}, fmt.Errorf("%w: %s's at %q isn't a time", ErrInvalid, wi.Ref, wi.At)
				}
				it := Item{Title: wi.Title, Ref: wi.Ref, URL: wi.URL, At: wi.At}
				if wi.Note != nil {
					it.Note = *wi.Note
				}
				g.Items = append(g.Items, it)
			}
			p.Groups = append(p.Groups, g)
		}
		f.Periods = append(f.Periods, p)
	}
	return f, nil
}

// Local wall-clock times, as the feed's machine and the phone's owner share
// a zone, or RFC 3339 with an offset.
var layouts = []string{"2006-01-02T15:04", "2006-01-02T15:04:05", time.RFC3339}

func validTime(s string) bool {
	for _, l := range layouts {
		if _, err := time.Parse(l, s); err == nil {
			return true
		}
	}
	return false
}
