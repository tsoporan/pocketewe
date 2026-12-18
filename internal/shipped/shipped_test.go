package shipped_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/tsoporan/pocketewe/internal/shipped"
)

func TestCheckURL(t *testing.T) {
	for _, ok := range []string{"http://127.0.0.1:7411/api/shipped", "https://feed.example.com/x"} {
		if _, err := shipped.CheckURL(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "127.0.0.1:7411", "file:///etc/passwd", "ftp://h/x", "http://", "http://u:p@h/x"} {
		if _, err := shipped.CheckURL(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestParseFixture(t *testing.T) {
	b, err := os.ReadFile("../fakeherdr/testdata/shipped.json")
	if err != nil {
		t.Fatal(err)
	}
	f, err := shipped.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Periods) != 3 || f.Periods[0].Key != "today" || !strings.HasPrefix(f.Standup, "Yesterday\n") {
		t.Errorf("fixture read as %+v", f)
	}
	// A null note is empty.
	if f.Periods[0].Groups[0].Items[0].Note != "" {
		t.Errorf("null note: %q", f.Periods[0].Groups[0].Items[0].Note)
	}
}

func TestParseKeepsAFeedThatOnlyHasAnError(t *testing.T) {
	f, err := shipped.Parse([]byte(`{"fetched":null,"error":"source down","periods":null,"standup":null}`))
	if err != nil || f.Error != "source down" || f.Periods == nil {
		t.Errorf("%+v %v", f, err)
	}
}

func TestParseRefuses(t *testing.T) {
	item := func(url, at string) string {
		return `{"periods":[{"key":"today","label":"Today","count":1,"groups":[{"title":"g","note":"","tone":"kind","items":[{"title":"t","ref":"r#1","url":"` + url + `","at":"` + at + `","note":null}]}]}]}`
	}
	for name, body := range map[string]string{
		"not json":       `[`,
		"empty":          `{}`,
		"no label":       `{"periods":[{"key":"today","count":0,"groups":[]}]}`,
		"repeated key":   `{"periods":[{"key":"a","label":"A","count":0},{"key":"a","label":"B","count":0}]}`,
		"negative count": `{"periods":[{"key":"a","label":"A","count":-1}]}`,
		"script link":    item("javascript:alert(1)", "2026-01-15T10:00"),
		"data link":      item("data:text/html,x", "2026-01-15T10:00"),
		"bad time":       item("https://example.com/1", "yesterday"),
		"bad fetched":    `{"fetched":"soon","error":"x"}`,
	} {
		if _, err := shipped.Parse([]byte(body)); !errors.Is(err, shipped.ErrInvalid) {
			t.Errorf("%s: %v, want ErrInvalid", name, err)
		}
	}
	// Local minutes, seconds and RFC 3339 are all times.
	for _, at := range []string{"2026-01-15T10:00", "2026-01-15T10:00:05", "2026-01-15T10:00:00-05:00"} {
		if _, err := shipped.Parse([]byte(item("https://example.com/1", at))); err != nil {
			t.Errorf("%s: %v", at, err)
		}
	}
}

func TestFetch(t *testing.T) {
	serve := func(status int, body string) *shipped.Client {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		}))
		t.Cleanup(ts.Close)
		u, err := shipped.CheckURL(ts.URL)
		if err != nil {
			t.Fatal(err)
		}
		return shipped.NewClient(u)
	}
	if _, err := serve(http.StatusOK, `{"error":"x"}`).Fetch(t.Context()); err != nil {
		t.Errorf("good feed: %v", err)
	}
	if _, err := serve(http.StatusServiceUnavailable, ``).Fetch(t.Context()); !errors.Is(err, shipped.ErrUnreachable) {
		t.Errorf("503: %v", err)
	}
	if _, err := serve(http.StatusFound, ``).Fetch(t.Context()); !errors.Is(err, shipped.ErrUnreachable) {
		t.Errorf("a redirect was followed: %v", err)
	}
	big := `{"error":"` + strings.Repeat("x", shipped.MaxBody) + `"}`
	if _, err := serve(http.StatusOK, big).Fetch(t.Context()); !errors.Is(err, shipped.ErrInvalid) {
		t.Errorf("over the cap: %v", err)
	}
}
