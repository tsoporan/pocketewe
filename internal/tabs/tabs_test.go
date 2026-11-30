package tabs

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/tsoporan/herdr-pocket/internal/fakeherdr"
	"github.com/tsoporan/herdr-pocket/internal/herdr"
	"github.com/tsoporan/herdr-pocket/internal/hub"
)

type fakeTabs struct {
	tabs    []herdr.Tab
	renamed map[string]string
}

func (f *fakeTabs) Tabs(context.Context, string) ([]herdr.Tab, error) { return f.tabs, nil }

func (f *fakeTabs) RenameTab(_ context.Context, id, label string) error {
	for i := range f.tabs {
		if f.tabs[i].TabID == id {
			f.tabs[i].Label = label
		}
	}
	f.renamed[id] = label
	return nil
}

func TestOnce(t *testing.T) {
	f := &fakeTabs{renamed: map[string]string{}, tabs: []herdr.Tab{
		{TabID: "w1:t1", Label: "3"},                   // herdr's default
		{TabID: "w1:t2", Label: "deploy notes"},        // named by hand
		{TabID: "w1:t3", Label: "fix-login"},           // its agent's name (started from the phone)
		{TabID: "w1:t4", Label: "[cc] Same as before"}, // already its label
	}}
	titles := []hub.TabTitle{
		{TabID: "w1:t1", Kind: "claude", Title: "Rename the config loader"},
		{TabID: "w1:t2", Kind: "claude", Title: "Something else"},
		{TabID: "w1:t3", Kind: "codex", AgentName: "fix-login", Title: "Fix the login redirect"},
		{TabID: "w1:t4", Kind: "claude", Title: "Same as before"},
	}
	n := New(f, func() []hub.TabTitle { return titles }, t.Logf)
	n.Once(t.Context())
	want := map[string]string{"w1:t1": "[cc] Rename the config loader", "w1:t3": "[cdx] Fix the login redirect"}
	if len(f.renamed) != len(want) {
		t.Fatalf("renamed %v, want %v", f.renamed, want)
	}
	for id, l := range want {
		if f.renamed[id] != l {
			t.Errorf("%s: %q, want %q", id, f.renamed[id], l)
		}
	}

	// A new title follows on a tab this namer named; a hand rename stops it.
	titles[0].Title = "Config loader, round two"
	f.renamed = map[string]string{}
	n.Once(t.Context())
	if f.renamed["w1:t1"] != "[cc] Config loader, round two" {
		t.Errorf("follow-up rename %v", f.renamed)
	}
	f.tabs[0].Label = "mine"
	titles[0].Title = "Third title"
	f.renamed = map[string]string{}
	n.Once(t.Context())
	if len(f.renamed) != 0 {
		t.Errorf("renamed a hand-named tab: %v", f.renamed)
	}
}

// After a restart the namer has forgotten what it gave, but a label with
// a kind's tag is its own: it follows the title. An untagged one is kept.
func TestTaggedLabelIsOurs(t *testing.T) {
	f := &fakeTabs{renamed: map[string]string{}, tabs: []herdr.Tab{
		{TabID: "w1:t1", Label: "[agy] Old title"},
		{TabID: "w1:t2", Label: "Old title"},
		// Untagged, as the namer named it before tags (cut at 24).
		{TabID: "w1:t3", Label: "Database migration…"},
	}}
	titles := []hub.TabTitle{
		{TabID: "w1:t1", Kind: "agy", Title: "New title"},
		{TabID: "w1:t2", Kind: "agy", Title: "New title"},
		{TabID: "w1:t3", Kind: "claude", Title: "Database migration plan for the release"},
	}
	New(f, func() []hub.TabTitle { return titles }, t.Logf).Once(t.Context())
	if len(f.renamed) != 2 || f.renamed["w1:t1"] != "[agy] New title" || f.renamed["w1:t3"] != "[cc] Database migration plan…" {
		t.Errorf("renamed %v", f.renamed)
	}
}

func TestKindLabel(t *testing.T) {
	for _, c := range []struct{ kind, title, want string }{
		{"claude", "Short", "[cc] Short"},
		{"codex", "Short", "[cdx] Short"},
		{"agy", "Short", "[agy] Short"},
		{"grok", "Short", "[grk] Short"},
		{"pi", "Short", "Short"}, // no tag for a kind without one
		{"codex", "Database migration plan for the release", "[cdx] Database migration plan…"},
	} {
		if got := KindLabel(c.kind, c.title); got != c.want {
			t.Errorf("KindLabel(%q, %q) = %q, want %q", c.kind, c.title, got, c.want)
		}
		if n := len([]rune(KindLabel(c.kind, c.title))); n > maxLabel+6 {
			t.Errorf("%q: %d runes", c.title, n)
		}
	}
}

func TestLabel(t *testing.T) {
	for in, want := range map[string]string{
		"Short":         "Short",
		"  Two\nlines ": "Two lines",
		"Database migration plan for the release":  "Database migration plan…",
		"Averyveryverylongsinglewordwithoutspaces": "Averyveryverylongsingleword…",
	} {
		if got := Label(in); got != want {
			t.Errorf("Label(%q) = %q, want %q", in, got, want)
		}
	}
}

// The fake's tab.rename, through the real client.
func TestRenameTabThroughHerdr(t *testing.T) {
	fx := fakeherdr.Studio()
	if len(fx.Tabs) == 0 {
		t.Skip("fixture has no tabs")
	}
	srv, err := fakeherdr.Listen(filepath.Join(t.TempDir(), "h.sock"), fx)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	c := herdr.NewClient(srv.Addr())
	id := fx.Tabs[0].TabID
	if err := c.RenameTab(t.Context(), id, "Renamed"); err != nil {
		t.Fatal(err)
	}
	tabs, err := c.Tabs(t.Context(), "")
	if err != nil || tabs[0].Label != "Renamed" {
		t.Errorf("tabs %+v, %v", tabs, err)
	}
}
