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
		{TabID: "w1:t1", Label: "3"},              // herdr's default
		{TabID: "w1:t2", Label: "deploy notes"},   // named by hand
		{TabID: "w1:t3", Label: "fix-login"},      // its agent's name (started from the phone)
		{TabID: "w1:t4", Label: "Same as before"}, // already its title
	}}
	titles := []hub.TabTitle{
		{TabID: "w1:t1", Title: "Rename the config loader"},
		{TabID: "w1:t2", Title: "Something else"},
		{TabID: "w1:t3", AgentName: "fix-login", Title: "Fix the login redirect"},
		{TabID: "w1:t4", Title: "Same as before"},
	}
	n := New(f, func() []hub.TabTitle { return titles }, t.Logf)
	n.Once(t.Context())
	want := map[string]string{"w1:t1": "Rename the config loader", "w1:t3": "Fix the login redirect"}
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
	if f.renamed["w1:t1"] != "Config loader, round two" {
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

func TestLabel(t *testing.T) {
	for in, want := range map[string]string{
		"Short":         "Short",
		"  Two\nlines ": "Two lines",
		"Database migration plan for the release":  "Database migration…",
		"Averyveryverylongsinglewordwithoutspaces": "Averyveryverylongsingle…",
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
