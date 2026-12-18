package hub_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/tsoporan/pocketewe/internal/fakeherdr"
	"github.com/tsoporan/pocketewe/internal/harness"
	"github.com/tsoporan/pocketewe/internal/herdr"
	"github.com/tsoporan/pocketewe/internal/hub"
	"github.com/tsoporan/pocketewe/internal/transcript"
)

// prompts are Claude Code's prompts for these commands, waiting in one pane.
func prompts(t *testing.T, commands ...string) []string {
	t.Helper()
	b, err := os.ReadFile("../answer/testdata/claude-bash-queued.txt")
	if err != nil {
		t.Fatal(err)
	}
	out := make([]string, len(commands))
	for i, c := range commands {
		n := string(rune('1'+i)) + " of " + string(rune('0'+len(commands)))
		out[i] = strings.NewReplacer("1 of 2", n, "mkdir -p cache", c).Replace(string(b))
	}
	return out
}

const apiSession = "0f3c9a2e-7b41-4d6a-9e10-000000000001" // w1:p1's

func decisions(t *testing.T, h *hub.Hub, pane, what string, ok func([]hub.Decision) bool) []hub.Decision {
	t.Helper()
	var last []hub.Decision
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		s, sub, err := h.Subscribe()
		if err != nil {
			continue
		}
		sub.Close()
		for _, a := range s.Agents {
			if a.PaneID == pane {
				last = a.Decisions
			}
		}
		if ok(last) {
			return last
		}
	}
	t.Fatalf("no %s; last %+v", what, last)
	return nil
}

// Nobody watches the pane: its decisions are read all the same. The next one
// takes the first one's place with no word from herdr, and the push engine
// hears of it once.
func TestDecisionsOfABlockedPane(t *testing.T) {
	srv := fake(t)
	if err := srv.SetPrompts("w1:p1", 0, prompts(t, "bun add idb-keyval", "bun test")...); err != nil {
		t.Fatal(err)
	}
	h := hub.New(herdr.NewClient(srv.Addr()), "studio", transcript.NewReader("../fakeherdr/testdata/claude"))
	p := newRecorder()
	h.SetPusher(p)
	if err := h.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	first := decisions(t, h, "w1:p1", "first decision", func(d []hub.Decision) bool { return len(d) == 1 })[0]
	if !first.OnScreen || first.Command != "bun add idb-keyval" || first.Title != "" || first.More != 1 || first.Who != "A general-purpose agent" || first.At.IsZero() {
		t.Errorf("first %+v", first)
	}
	// The hook tells of the second: it gets its own row, behind the first.
	h.Asked("w1:p1", "claude", harness.Ask{Session: apiSession, Agent: "a2", Type: "general-purpose", Tool: "Bash", Kind: harness.Execute,
		Subject: "bun test", Input: json.RawMessage(`{"command":"bun test"}`), At: time.Now()})
	both := decisions(t, h, "w1:p1", "row for the queued one", func(d []hub.Decision) bool { return len(d) == 2 })
	if both[0].ID != first.ID || both[0].More != 0 || both[1].OnScreen || both[1].Command != "bun test" || both[1].Who != "general-purpose agent" {
		t.Errorf("both %+v", both)
	}
	p.mu.Lock()
	before, _ := p.lastAgent("w1:p1")
	p.mu.Unlock()
	if before.Follows {
		t.Error("the first one follows nothing")
	}

	if err := sendKeys(t, srv, "w1:p1", "1"); err != nil {
		t.Fatal(err)
	}
	next := decisions(t, h, "w1:p1", "second decision", func(d []hub.Decision) bool { return len(d) == 1 && d[0].ID != first.ID })[0]
	if !next.OnScreen || next.Command != "bun test" || next.More != 0 {
		t.Errorf("next %+v", next)
	}
	p.wait(t, "the engine hears of the second", func(p *pushRecorder) bool {
		a, _ := p.lastAgent("w1:p1")
		return a.Follows && a.Seq != before.Seq && a.Status == "blocked"
	})
	if err := sendKeys(t, srv, "w1:p1", "1"); err != nil {
		t.Fatal(err)
	}
	decisions(t, h, "w1:p1", "end of them", func(d []hub.Decision) bool { return len(d) == 0 })
}

// The steps of one question are one decision: no new alert for each.
func TestQuestionStepsAreOneDecision(t *testing.T) {
	srv := fake(t)
	h := hub.New(herdr.NewClient(srv.Addr()), "studio", transcript.NewReader("../fakeherdr/testdata/claude"))
	p := newRecorder()
	h.SetPusher(p)
	if err := h.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	decisions(t, h, "w2:p1", "question", func(d []hub.Decision) bool { return len(d) == 1 && strings.HasPrefix(d[0].Title, "Which database") })
	if err := sendKeys(t, srv, "w2:p1", "1"); err != nil {
		t.Fatal(err)
	}
	decisions(t, h, "w2:p1", "second step", func(d []hub.Decision) bool { return len(d) == 1 && strings.HasPrefix(d[0].Title, "When should") })
	p.mu.Lock()
	defer p.mu.Unlock()
	if a, _ := p.lastAgent("w2:p1"); a.Follows {
		t.Error("a step alerts like a new decision")
	}
}

func sendKeys(t *testing.T, srv *fakeherdr.Server, pane, key string) error {
	return herdr.NewClient(srv.Addr()).SendKeys(t.Context(), pane, []string{key})
}
