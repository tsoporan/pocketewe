package server_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/tsoporan/pocketewe/internal/server"
)

// feedServer serves body as a Shipped feed with status.
func feedServer(t *testing.T, status int, body string) string {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(ts.Close)
	return ts.URL + "/api/shipped"
}

// getShipped GETs /api/shipped as the app would, from its own origin.
func getShipped(t *testing.T, e env, site string) (int, map[string]any) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, e.url+"/api/shipped", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Sec-Fetch-Site", site)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var body map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&body)
	return resp.StatusCode, body
}

func fixtureFeed(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("../fakeherdr/testdata/shipped.json")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestShippedFeedIsPassedOn(t *testing.T) {
	e := startWith(t, options{shipped: feedServer(t, http.StatusOK, fixtureFeed(t))})
	_, snap := dialAs(t, e, owner)
	if snap.Shipped == "" {
		t.Fatal("the snapshot doesn't name the feed, so the tab is hidden")
	}
	status, body := getShipped(t, e, "same-origin")
	if status != http.StatusOK {
		t.Fatalf("GET /api/shipped: %d %v", status, body)
	}
	periods, _ := body["periods"].([]any)
	if len(periods) != 3 || body["standup"] == "" {
		t.Errorf("feed not passed on: %v", body)
	}
}

func TestShippedTabHiddenWithoutFeed(t *testing.T) {
	e := start(t)
	_, snap := dialAs(t, e, owner)
	if snap.Shipped != "" {
		t.Errorf("snapshot shipped %q without --shipped-feed", snap.Shipped)
	}
	if status, _ := getShipped(t, e, "same-origin"); status != http.StatusNotFound {
		t.Errorf("GET /api/shipped without a feed: %d, want 404", status)
	}
}

func TestShippedFeedErrorsAreSaid(t *testing.T) {
	dead := httptest.NewServer(http.NotFoundHandler())
	deadURL := dead.URL + "/api/shipped"
	dead.Close()
	for name, tc := range map[string]struct {
		url  string
		code string
	}{
		"down":        {deadURL, server.CodeFeedDown},
		"http error":  {feedServer(t, http.StatusInternalServerError, `{}`), server.CodeFeedDown},
		"not json":    {feedServer(t, http.StatusOK, `<html>`), server.CodeFeedInvalid},
		"wrong shape": {feedServer(t, http.StatusOK, `{"periods":[]}`), server.CodeFeedInvalid},
		"script link": {feedServer(t, http.StatusOK, `{"periods":[{"key":"today","label":"Today","count":1,"groups":[{"title":"x","items":[{"title":"a","ref":"r#1","url":"javascript:alert(1)","at":"2026-01-15T10:00"}]}]}]}`), server.CodeFeedInvalid},
	} {
		t.Run(name, func(t *testing.T) {
			e := startWith(t, options{shipped: tc.url})
			status, body := getShipped(t, e, "same-origin")
			if status != http.StatusBadGateway || body["code"] != tc.code || body["message"] == "" {
				t.Errorf("%d %v, want 502 %s", status, body, tc.code)
			}
		})
	}
}

func TestShippedFeedRefusesOtherSites(t *testing.T) {
	e := startWith(t, options{shipped: feedServer(t, http.StatusOK, fixtureFeed(t))})
	if status, _ := getShipped(t, e, "cross-site"); status != http.StatusForbidden {
		t.Errorf("cross-site GET /api/shipped: %d, want 403", status)
	}
}

func TestShippedFeedRefusesStrangers(t *testing.T) {
	e := startWith(t, options{shipped: feedServer(t, http.StatusOK, fixtureFeed(t))})
	e.who.set(stranger, nil)
	if status, _ := getShipped(t, e, "same-origin"); status != http.StatusForbidden {
		t.Errorf("a stranger's GET /api/shipped: %d, want 403", status)
	}
}
