package fakeherdr

import (
	"encoding/json"
	"net/http"
	"time"
)

// localMinute is the feed's time layout: local wall-clock minutes.
const localMinute = "2006-01-02T15:04"

// FreshShipped returns a Shipped feed fixture (testdata/shipped.json) with
// its times moved up so fetched is two minutes before now, keeping every
// merge's age.
func FreshShipped(data []byte, now time.Time) ([]byte, error) {
	var feed map[string]any
	if err := json.Unmarshal(data, &feed); err != nil {
		return nil, err
	}
	fetched, err := time.ParseInLocation(localMinute, feed["fetched"].(string), time.Local)
	if err != nil {
		return nil, err
	}
	shift := now.Add(-2 * time.Minute).Sub(fetched).Truncate(time.Minute)
	move := func(v any) any {
		s, ok := v.(string)
		if !ok {
			return v
		}
		t, err := time.ParseInLocation(localMinute, s, time.Local)
		if err != nil {
			return v
		}
		return t.Add(shift).Format(localMinute)
	}
	feed["fetched"] = move(feed["fetched"])
	for _, p := range feed["periods"].([]any) {
		for _, g := range p.(map[string]any)["groups"].([]any) {
			for _, it := range g.(map[string]any)["items"].([]any) {
				item := it.(map[string]any)
				item["at"] = move(item["at"])
			}
		}
	}
	return json.Marshal(feed)
}

// ShippedHandler serves a Shipped feed for --dev: GET /shipped is feed as
// given, and GET /shipped/source-down the same with the feed's own error
// set, as when its source stopped answering.
func ShippedHandler(feed []byte) http.Handler {
	down := feed
	var m map[string]any
	if json.Unmarshal(feed, &m) == nil {
		m["error"] = "The source didn't answer; this is what was read last."
		if b, err := json.Marshal(m); err == nil {
			down = b
		}
	}
	mux := http.NewServeMux()
	serve := func(body []byte) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(body)
		}
	}
	mux.HandleFunc("GET /shipped", serve(feed))
	mux.HandleFunc("GET /shipped/source-down", serve(down))
	return mux
}
