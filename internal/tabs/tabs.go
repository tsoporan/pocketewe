// Package tabs names herdr tabs after the agent in them, as Claude Code's
// own hooks can for its tabs, for every agent kind herdr-pocket reads a
// title for. It is off unless asked for (--name-tabs).
//
// A tab is renamed only while its label is one nobody chose: herdr's
// default (the tab's number), the name of the agent in it (what a tab
// started from the phone is called), or the name this package last gave
// it. A tab someone renamed by hand keeps its name.
//
// A label starts with a short tag for the agent's kind ([cc] Claude Code,
// [cdx] Codex, [agy] agy, [grk] Grok), so the bar shows who is in each tab.
// A label that starts with a tag counts as this package's own, also after a
// restart.
package tabs

import (
	"context"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tsoporan/herdr-pocket/internal/herdr"
	"github.com/tsoporan/herdr-pocket/internal/hub"
)

// maxLabel is a title's length in runes in a label, before the kind's tag:
// every tab shares one bar.
const maxLabel = 28

// oldMaxLabel is the title length labels were cut at before 2026-11-30,
// with no tag: such a label is this package's own, from before a restart.
const oldMaxLabel = 24

// every is how often the tabs are checked.
const every = 5 * time.Second

var defaultLabel = regexp.MustCompile(`^[0-9]+$`)

// kindTags are the label tags, by herdr agent kind.
var kindTags = map[string]string{"claude": "[cc]", "codex": "[cdx]", "agy": "[agy]", "grok": "[grk]"}

// tagged matches a label that starts with one of kindTags.
var tagged = regexp.MustCompile(`^\[(cc|cdx|agy|grk)\] `)

// Herdr is what the namer calls.
type Herdr interface {
	Tabs(ctx context.Context, workspaceID string) ([]herdr.Tab, error)
	RenameTab(ctx context.Context, tabID, label string) error
}

// Namer renames tabs. Run it on its own goroutine.
type Namer struct {
	herdr  Herdr
	titles func() []hub.TabTitle
	logf   func(format string, args ...any)
	given  map[string]string // tab id → the label this namer gave it
}

// New returns a namer that reads titles from titles and renames through h.
func New(h Herdr, titles func() []hub.TabTitle, logf func(string, ...any)) *Namer {
	return &Namer{herdr: h, titles: titles, logf: logf, given: map[string]string{}}
}

// Run checks the tabs every few seconds until ctx ends.
func (n *Namer) Run(ctx context.Context) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		n.Once(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Once renames each tab whose label is still a default to its title.
func (n *Namer) Once(ctx context.Context) {
	titles := n.titles()
	if len(titles) == 0 {
		return
	}
	tabs, err := n.herdr.Tabs(ctx, "")
	if err != nil {
		if ctx.Err() == nil {
			n.logf("tabs: list: %v", err)
		}
		return
	}
	labels := make(map[string]string, len(tabs))
	for _, t := range tabs {
		labels[t.TabID] = t.Label
	}
	for _, tt := range titles {
		current, ok := labels[tt.TabID]
		want := KindLabel(tt.Kind, tt.Title)
		if !ok || want == "" || current == want {
			continue
		}
		ours := defaultLabel.MatchString(current) || current == n.given[tt.TabID] || tagged.MatchString(current) ||
			current == Label(tt.Title) || current == cut(tt.Title, oldMaxLabel)
		if !ours && (tt.AgentName == "" || current != tt.AgentName) {
			continue // named by hand
		}
		if err := n.herdr.RenameTab(ctx, tt.TabID, want); err != nil {
			if ctx.Err() == nil {
				n.logf("tabs: rename %s: %v", tt.TabID, err)
			}
			continue
		}
		n.given[tt.TabID] = want
	}
}

// KindLabel is the label for a title of an agent of kind: its tag, a space
// and the title cut as Label cuts it. A kind without a tag gets the title
// alone.
func KindLabel(kind, title string) string {
	tag, ok := kindTags[kind]
	l := Label(title)
	if !ok {
		return l
	}
	if l == "" {
		return ""
	}
	return tag + " " + l
}

// Label shortens a title to a tab label: one line, at most maxLabel runes,
// a long one cut at a word with "…".
func Label(title string) string { return cut(title, maxLabel) }

func cut(title string, max int) string {
	title = strings.Join(strings.Fields(title), " ")
	if utf8.RuneCountInString(title) <= max {
		return title
	}
	cut := string([]rune(title)[:max-1])
	if i := strings.LastIndexByte(cut, ' '); i > 0 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,.;:") + "…"
}
