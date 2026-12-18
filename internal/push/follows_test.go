package push

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/tsoporan/pocketewe/internal/answer"
)

// The next of several asks takes the place of the one just answered: it shows
// at once without a sound, and buzzes when the cooldown ends if it still
// waits.
func TestFollowingAskShowsThenBuzzes(t *testing.T) {
	r := newRig(t)
	d := newDevice(t, "dev-a")
	r.subscribe(d, noDesk())
	r.svc.Observe(nil)
	r.svc.Observe([]Agent{blocked(2)})
	if got := r.decode(d, r.at(3*time.Second)); len(got) != 1 || got[0].msg.Silent {
		t.Fatalf("first alert: %+v", got)
	}
	next := blocked(3)
	next.Follows = true
	r.clk.Set(r.start.Add(20 * time.Second))
	r.svc.Observe([]Agent{next})
	if got := r.decode(d, r.at(23*time.Second)); len(got) != 1 || !got[0].msg.Silent || got[0].msg.Kind != "blocked" {
		t.Fatalf("the next one: %+v, want a silent alert", got)
	}
	if got := r.at(40 * time.Second); len(got) != 0 {
		t.Fatalf("%d pushes while it waits", len(got))
	}
	if got := r.decode(d, r.at(63*time.Second)); len(got) != 1 || got[0].msg.Silent {
		t.Fatalf("after the cooldown: %+v, want a buzz", got)
	}
	if got := r.at(200 * time.Second); len(got) != 0 {
		t.Fatalf("%d more pushes", len(got))
	}
}

// Answered in time, it never buzzes.
func TestFollowingAskAnswered(t *testing.T) {
	r := newRig(t)
	d := newDevice(t, "dev-a")
	r.subscribe(d, noDesk())
	r.svc.Observe(nil)
	r.svc.Observe([]Agent{blocked(2)})
	r.at(3 * time.Second)
	next := blocked(3)
	next.Follows = true
	r.clk.Set(r.start.Add(20 * time.Second))
	r.svc.Observe([]Agent{next})
	r.at(23 * time.Second)
	r.svc.Observe([]Agent{with(blocked(4), "working", 4)})
	if got := r.decode(d, r.at(30*time.Second)); len(got) != 1 || got[0].msg.Kind != "clear" {
		t.Fatalf("after the answer: %+v, want a clear", got)
	}
	if got := r.at(70 * time.Second); len(got) != 0 {
		t.Fatalf("%d pushes for an answered ask", len(got))
	}
}

// A subagent's ask says who asks, where that belongs and how many wait; with
// two that could be asking there are no buttons.
func TestAlertNamesWhoAsks(t *testing.T) {
	q := bashQuestion()
	q.Asker = &answer.Asker{Evidence: "hook", More: 2, Agents: []answer.AskingAgent{{Name: "settings-ui"}}, Group: &answer.AskingGroup{Name: "offline", Phase: "Build"}}
	ask := func(context.Context, string) (*answer.Question, error) { return q, nil }
	r := answerRig(t, ask, ownerOnly)
	got := alertOnce(t, r, newDevice(t, "dev-a")).msg
	if got.Title != "settings-ui wants to run a command" || got.Name != "settings-ui" || got.Answer == nil {
		t.Errorf("payload %+v", got)
	}
	if lines := strings.Split(got.Body, "\n"); len(lines) != 2 || lines[0] != "Wants to run: rm -rf dist && bun run build" || lines[1] != agentTitle(blocked(2))+" › Build · 2 more waiting" {
		t.Errorf("body %q", got.Body)
	}

	q.Asker = &answer.Asker{Evidence: "ambiguous", Agents: []answer.AskingAgent{{Name: "cache"}, {Name: "sync"}}}
	r = answerRig(t, ask, ownerOnly)
	if got := alertOnce(t, r, newDevice(t, "dev-a")).msg; got.Title != "cache or sync wants to run a command" || got.Answer != nil {
		t.Errorf("two could be asking: %+v", got)
	}

	q.Asker = &answer.Asker{Evidence: "records", Main: true}
	r = answerRig(t, ask, ownerOnly)
	if got := alertOnce(t, r, newDevice(t, "dev-a")).msg; got.Title != agentTitle(blocked(2)) || got.Name != "" || got.Answer == nil || !strings.HasPrefix(got.Body, "Wants to run: ") {
		t.Errorf("the main agent: %+v", got)
	}
}
