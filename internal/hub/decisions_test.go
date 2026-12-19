package hub_test

import (
	"encoding/json"
	"os"
	"strings"
	"sync/atomic"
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
	return promptsOf(t, "claude-bash-queued.txt", commands...)
}

// promptsOf are prompts as on the screen of the fixture.
func promptsOf(t *testing.T, fixture string, commands ...string) []string {
	t.Helper()
	b, err := os.ReadFile("../answer/testdata/" + fixture)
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

const named = "claude-bash-named.txt" // herdr takes this screen for a working agent's

func agentOf(t *testing.T, h *hub.Hub, pane, what string, ok func(hub.Agent) bool) hub.Agent {
	t.Helper()
	var last hub.Agent
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		s, sub, err := h.Subscribe()
		if err != nil {
			continue
		}
		sub.Close()
		for _, a := range s.Agents {
			if a.PaneID == pane {
				last = a
			}
		}
		if ok(last) {
			return last
		}
	}
	t.Fatalf("no %s; last %+v", what, last)
	return last
}

// relist makes the hub list herdr's agents again, and waits until it has.
func relist(t *testing.T, srv *fakeherdr.Server, h *hub.Hub, pane string) {
	t.Helper()
	if err := srv.SetFocus(pane); err != nil {
		t.Fatal(err)
	}
	agentOf(t, h, pane, "re-list", func(a hub.Agent) bool { return a.Focused })
}

// A prompt is up and herdr goes over to working: nothing changes, so its
// question can still be answered and nobody is alerted again. The next one is
// seen too, and the end of them.
func TestPromptOutlivesHerdrsWord(t *testing.T) {
	srv := fake(t)
	if err := srv.SetPrompts("w1:p1", 0, promptsOf(t, named, "bun add idb-keyval", "bun test")...); err != nil {
		t.Fatal(err)
	}
	h := newHub(srv)
	p := newRecorder()
	h.SetPusher(p)
	if err := h.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	relist(t, srv, h, "w1:p3")
	first := decisions(t, h, "w1:p1", "first decision", func(d []hub.Decision) bool { return len(d) == 1 })[0]
	q, err := h.Question(t.Context(), "w1:p1")
	if err != nil || q == nil {
		t.Fatalf("question %+v, %v", q, err)
	}
	p.mu.Lock()
	before, _ := p.lastAgent("w1:p1")
	since := len(p.sets)
	p.mu.Unlock()

	if err := srv.Misread("w1:p1", herdr.StatusWorking); err != nil {
		t.Fatal(err)
	}
	relist(t, srv, h, "w2:p2")
	for range 2 {
		if up, err := h.StillAsks(t.Context(), "w1:p1", q); err != nil || !up {
			t.Fatalf("the question is gone: %t, %v", up, err)
		}
	}
	if now, err := h.Question(t.Context(), "w1:p1"); err != nil || now == nil || now.ID != q.ID || !h.Blocked("w1:p1") {
		t.Errorf("question %+v, %v; want %s", now, err, q.ID)
	}
	p.mu.Lock()
	for _, set := range p.sets[since:] {
		for _, a := range set {
			if a.PaneID == "w1:p1" && (a.Status != "blocked" || a.Seq != before.Seq) {
				t.Errorf("the push engine heard %+v", a)
			}
		}
	}
	p.mu.Unlock()

	if err := sendKeys(t, srv, "w1:p1", "1"); err != nil {
		t.Fatal(err)
	}
	decisions(t, h, "w1:p1", "second decision", func(d []hub.Decision) bool { return len(d) == 1 && d[0].ID != first.ID && d[0].Command == "bun test" })
	p.wait(t, "the engine hears of the second", func(p *pushRecorder) bool {
		a, _ := p.lastAgent("w1:p1")
		return a.Follows && a.Seq != before.Seq && a.Status == "blocked"
	})
	if err := sendKeys(t, srv, "w1:p1", "1"); err != nil {
		t.Fatal(err)
	}
	p.wait(t, "the engine hears of the end", func(p *pushRecorder) bool { a, _ := p.lastAgent("w1:p1"); return a.Status == "working" })
	if a := agentOf(t, h, "w1:p1", "working agent", func(a hub.Agent) bool { return a.Status == herdr.StatusWorking }); len(a.Decisions) != 0 {
		t.Errorf("decisions %+v", a.Decisions)
	}
}

// herdr says working all along: the hook's report has the screen read, and the
// prompt on it alerts. A report alone does nothing.
func TestPromptWhileHerdrSaysWorking(t *testing.T) {
	srv := fake(t)
	if err := srv.SetStatus("w1:p1", herdr.StatusWorking); err != nil {
		t.Fatal(err)
	}
	var skipped atomic.Int64
	h := newHub(srv)
	h.SetNow(func() time.Time { return time.Now().Add(time.Duration(skipped.Load())) })
	p := newRecorder()
	h.SetPusher(p)
	if err := h.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	ask := func() {
		h.Asked("w1:p1", "claude", harness.Ask{Session: apiSession, Agent: "a2", Type: "general-purpose", Tool: "Bash", Kind: harness.Execute,
			Subject: "bun test", Input: json.RawMessage(`{"command":"bun test"}`), At: time.Now().Add(time.Duration(skipped.Load()))})
	}
	question := func(want bool, when string) {
		t.Helper()
		for range 2 { // the first read may be what finds it
			if q, err := h.Question(t.Context(), "w1:p1"); err != nil || q != nil && !want {
				t.Fatalf("%s: question %+v, %v", when, q, err)
			}
		}
		if h.Blocked("w1:p1") != want {
			t.Fatalf("%s: blocked %t", when, !want)
		}
	}
	ask()
	question(false, "a report, no prompt")
	skipped.Add(int64(time.Minute))
	if err := srv.SetPrompts("w1:p1", 0, promptsOf(t, named, "bun test")...); err != nil {
		t.Fatal(err)
	}
	question(false, "a prompt long after the last report")
	p.mu.Lock()
	before, _ := p.lastAgent("w1:p1")
	p.mu.Unlock()

	ask()
	d := decisions(t, h, "w1:p1", "decision", func(d []hub.Decision) bool { return len(d) == 1 })[0]
	if !d.OnScreen || d.Command != "bun test" || d.Who == "" {
		t.Errorf("decision %+v", d)
	}
	p.wait(t, "the alert", func(p *pushRecorder) bool {
		a, _ := p.lastAgent("w1:p1")
		return a.Status == "blocked" && a.Seq != before.Seq && !a.Follows
	})
	if err := sendKeys(t, srv, "w1:p1", "1"); err != nil {
		t.Fatal(err)
	}
	p.wait(t, "its end", func(p *pushRecorder) bool { a, _ := p.lastAgent("w1:p1"); return a.Status == "working" })
}

// The hub starts while such a prompt is up: there is no report of it.
func TestPromptUpAtStart(t *testing.T) {
	srv := fake(t)
	if err := srv.SetStatus("w1:p1", herdr.StatusWorking); err != nil {
		t.Fatal(err)
	}
	if err := srv.SetPrompts("w1:p1", 0, promptsOf(t, named, "bun test")...); err != nil {
		t.Fatal(err)
	}
	h := newHub(srv)
	if err := h.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	agentOf(t, h, "w1:p1", "blocked agent", func(a hub.Agent) bool { return a.Status == herdr.StatusBlocked && len(a.Decisions) == 1 })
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
