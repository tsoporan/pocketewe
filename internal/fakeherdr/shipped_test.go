package fakeherdr

import (
	"encoding/json"
	"io"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/tsoporan/pocketewe/internal/shipped"
)

func TestFreshShipped(t *testing.T) {
	data, err := os.ReadFile("testdata/shipped.json")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.Local)
	out, err := FreshShipped(data, now)
	if err != nil {
		t.Fatal(err)
	}
	f, err := shipped.Parse(out)
	if err != nil {
		t.Fatalf("fresh fixture isn't a feed: %v", err)
	}
	if f.Fetched != "2026-12-01T11:58" {
		t.Errorf("fetched %q", f.Fetched)
	}
	// The fixture's newest merge was 42 minutes before it was fetched.
	if at := f.Periods[0].Groups[0].Items[0].At; at != "2026-12-01T11:16" {
		t.Errorf("newest merge at %q", at)
	}
}

func TestShippedHandlerSourceDown(t *testing.T) {
	data, err := os.ReadFile("testdata/shipped.json")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(ShippedHandler(data))
	defer ts.Close()
	resp, err := ts.Client().Get(ts.URL + "/shipped/source-down")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	var f shipped.Feed
	if err := json.Unmarshal(body, &f); err != nil || f.Error == "" || len(f.Periods) != 3 {
		t.Errorf("source-down: %+v %v", f, err)
	}
}
