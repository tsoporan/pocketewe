package push

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// finishedRig is a rig with one viewer's device that wants finished alerts.
func finishedRig(t *testing.T, desk int) (*rig, *device) {
	t.Helper()
	r := viewRig(t, nil, nil, ownerOnly)
	d := newDevice(t, "dev-a")
	set := DefaultSettings()
	set.Done, set.DeskMinutes = true, desk
	r.subscribe(d, set)
	r.svc.Identify(owner, "phone", 1001, nil)
	r.svc.Observe(nil)
	return r, d
}

func doneAgent(pane, name string, seq uint64) Agent {
	return Agent{PaneID: pane, Name: name, Workspace: "orchard", Status: "done", Seq: seq, Said: name + " is ready."}
}

func asking(a Agent, ask string) Agent { a.Asks, a.Said = true, ask; return a }

func idle(a Agent) Agent { a.Status, a.Seq = "idle", a.Seq+1; return a }

// Several finished agents are one notification, the one that asks first.
func TestFinishedIsOneNotification(t *testing.T) {
	r, d := finishedRig(t, 0)
	one, two, three := doneAgent("p1", "[cc] Fix login", 1), asking(doneAgent("p2", "[cdx] Dates", 1), "Switch the receipts page too?"), doneAgent("p3", "[agy] Docs", 1)
	r.svc.Observe([]Agent{one, two, three})
	got := r.decode(d, r.at(3*time.Second))
	want := message{Kind: "done", Tag: "finished", Title: "3 agents finished, 1 asks you something",
		Body: "[cdx] Dates: Switch the receipts page too?\n[cc] Fix login\n[agy] Docs", URL: "/"}
	if len(got) != 1 || got[0].msg != want {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}

	// One more within 15 minutes joins without a sound.
	four := doneAgent("p4", "[cc] Bump deps", 1)
	r.clk.Set(r.start.Add(5 * time.Minute))
	r.svc.Observe([]Agent{one, two, three, four})
	got = r.decode(d, r.at(5*time.Minute+3*time.Second))
	if len(got) != 1 || !got[0].msg.Silent || got[0].urgency != "low" || !strings.HasPrefix(got[0].msg.Title, "4 agents finished") {
		t.Fatalf("a fourth: %+v", got)
	}
	// Still unread when the 15 minutes are up: it buzzes then, once.
	if got := r.at(15 * time.Minute); len(got) != 0 {
		t.Fatalf("early: %d", len(got))
	}
	got = r.decode(d, r.at(15*time.Minute+3*time.Second))
	if len(got) != 1 || got[0].msg.Silent {
		t.Fatalf("the late buzz: %+v", got)
	}
	if got := r.at(2 * time.Hour); len(got) != 0 {
		t.Fatalf("buzzed again for nothing new: %d", len(got))
	}

	// Looked at one by one: nothing until the last, then one clear.
	r.svc.Observe([]Agent{idle(one), idle(two), three, idle(four)})
	if got := r.at(2*time.Hour + time.Minute); len(got) != 0 {
		t.Fatalf("one left: %d pushes", len(got))
	}
	r.svc.Observe([]Agent{idle(one), idle(two), idle(three), idle(four)})
	got = r.decode(d, r.at(2*time.Hour+2*time.Minute))
	if len(got) != 1 || got[0].msg.Kind != "clear" || got[0].msg.Tag != "finished" {
		t.Fatalf("the clear: %+v", got)
	}
}

// An agent that ends by asking buzzes 5 minutes after the last buzz, not 15;
// one that only finished still waits the 15, counted from that buzz.
func TestAnAskBuzzesSooner(t *testing.T) {
	r, d := finishedRig(t, 0)
	one, two, ask := doneAgent("p1", "one", 1), doneAgent("p2", "two", 1), asking(doneAgent("p3", "three", 1), "Merge it?")
	r.svc.Observe([]Agent{one})
	if got := r.decode(d, r.at(3*time.Second)); len(got) != 1 || got[0].msg.Silent {
		t.Fatalf("the first: %+v", got)
	}
	r.clk.Set(r.start.Add(time.Minute))
	r.svc.Observe([]Agent{one, ask})
	if got := r.decode(d, r.at(time.Minute+3*time.Second)); len(got) != 1 || !got[0].msg.Silent {
		t.Fatalf("the ask joins: %+v", got)
	}
	if got := r.at(5 * time.Minute); len(got) != 0 {
		t.Fatalf("early: %d", len(got))
	}
	got := r.decode(d, r.at(5*time.Minute+3*time.Second))
	if len(got) != 1 || got[0].msg.Silent || got[0].msg.Title != "2 agents finished, 1 asks you something" {
		t.Fatalf("the ask's buzz: %+v", got)
	}
	// The ask has buzzed, so it doesn't hurry the next one.
	r.clk.Set(r.start.Add(6 * time.Minute))
	r.svc.Observe([]Agent{one, two, ask})
	if got := r.decode(d, r.at(6*time.Minute+3*time.Second)); len(got) != 1 || !got[0].msg.Silent {
		t.Fatalf("one that only finished: %+v", got)
	}
	if got := r.at(20 * time.Minute); len(got) != 0 {
		t.Fatalf("early: %d", len(got))
	}
	if got := r.decode(d, r.at(20*time.Minute+3*time.Second)); len(got) != 1 || got[0].msg.Silent {
		t.Fatalf("its buzz: %+v", got)
	}
}

// An ask waits while someone is at the desk, like the rest.
func TestAnAskWaitsAtTheDesk(t *testing.T) {
	r, d := finishedRig(t, 5)
	one, ask := doneAgent("p1", "one", 1), asking(doneAgent("p2", "two", 1), "Merge it?")
	r.svc.Observe([]Agent{one})
	if got := r.at(3 * time.Second); len(got) != 1 {
		t.Fatalf("the first: %d", len(got))
	}
	r.clk.Set(r.start.Add(4 * time.Minute))
	r.svc.FocusEvent(r.start.Add(4 * time.Minute))
	r.svc.Observe([]Agent{one, ask})
	if got := r.at(8 * time.Minute); len(got) != 0 {
		t.Fatalf("sent while at the desk: %d", len(got))
	}
	if got := r.decode(d, r.at(9*time.Minute)); len(got) != 1 || got[0].msg.Silent {
		t.Fatalf("after the desk: %+v", got)
	}
}

// An agent read before the late buzz doesn't cause one.
func TestNoLateBuzzForReadAgents(t *testing.T) {
	r, _ := finishedRig(t, 0)
	one, two := doneAgent("p1", "one", 1), doneAgent("p2", "two", 1)
	r.svc.Observe([]Agent{one})
	r.at(3 * time.Second)
	r.svc.Observe([]Agent{one, two})
	if got := r.at(10 * time.Second); len(got) != 1 {
		t.Fatalf("the second: %d pushes", len(got))
	}
	r.svc.Seen(owner, "phone", "p2")
	if got := r.at(time.Hour); len(got) != 0 {
		t.Fatalf("buzzed for an agent opened in the app: %d", len(got))
	}
}

// At the desk, every finished agent waits. The ones still unread when the
// window ends come as one; a question of another agent doesn't wait.
func TestDeskHoldsEveryFinishedAgent(t *testing.T) {
	r, d := finishedRig(t, 5)
	one, two, three := doneAgent("p1", "one", 1), doneAgent("p2", "two", 1), doneAgent("p3", "three", 1)
	ask := with(blocked(0), "blocked", 1)
	r.svc.FocusEvent(r.start)
	r.svc.Observe([]Agent{one, two, three, ask})
	if got := r.decode(d, r.at(3*time.Second)); len(got) != 1 || got[0].msg.Kind != "blocked" {
		t.Fatalf("at the desk: %+v", got)
	}
	r.svc.FocusEvent(r.start.Add(3 * time.Minute)) // still there
	if got := r.at(6 * time.Minute); len(got) != 0 {
		t.Fatalf("sent while at the desk: %d", len(got))
	}
	r.svc.Observe([]Agent{one, idle(two), three, ask}) // looked at two
	got := r.decode(d, r.at(8*time.Minute))
	if len(got) != 1 || got[0].msg.Title != "2 agents finished" || got[0].msg.Silent {
		t.Fatalf("after the desk: %+v", got)
	}
	body := strings.Split(got[0].msg.Body, "\n")
	slices.Sort(body)
	if !slices.Equal(body, []string{"one", "three"}) {
		t.Errorf("body %q", got[0].msg.Body)
	}
}

// A day of eight agents finishing every few minutes: at most four buzzes an
// hour, and none is ever lost.
func TestFinishedBuzzesAreBounded(t *testing.T) {
	r, d := finishedRig(t, 0)
	agents := make([]Agent, 8)
	for i := range agents {
		agents[i] = idle(doneAgent(fmt.Sprintf("p%d", i), fmt.Sprintf("agent %d", i), 0))
	}
	buzzes, pushes := 0, 0
	for m := range 8 * 60 {
		at := time.Duration(m) * time.Minute
		r.clk.Set(r.start.Add(at))
		if m%3 == 0 {
			a := &agents[(m/3)%8]
			a.Status, a.Seq = "done", a.Seq+1
		}
		r.svc.Observe(slices.Clone(agents))
		for _, g := range r.decode(d, r.at(at+4*time.Second)) {
			pushes++
			if !g.msg.Silent {
				buzzes++
			}
		}
	}
	if buzzes > 8*4 || buzzes < 8*3 {
		t.Errorf("%d buzzes in 8 hours (%d pushes), want about 32", buzzes, pushes)
	}
}

// Names and asks of any length stay inside one notification.
func TestFinishedMessageFits(t *testing.T) {
	var agents []Agent
	for i := range 9 {
		agents = append(agents, asking(doneAgent(fmt.Sprint(i), strings.Repeat("ü", 80), 1), strings.Repeat("x ", 200)))
	}
	m := finishedMessage(agents, true)
	if n := len([]rune(m.Body)); n > maxBody || !strings.HasSuffix(m.Body, "\nand 5 more") || m.Title != "9 agents finished, 9 ask you something" {
		t.Errorf("%d runes, title %q body %q", n, m.Title, m.Body)
	}
	if m := finishedMessage(agents, false); strings.Contains(m.Body, "x x") {
		t.Errorf("someone who may not view the app gets %q", m.Body)
	}
}
