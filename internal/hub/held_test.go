package hub

import (
	"testing"
	"time"

	"github.com/tsoporan/pocketewe/internal/answer"
	"github.com/tsoporan/pocketewe/internal/harness"
	"github.com/tsoporan/pocketewe/internal/herdr"
	"github.com/tsoporan/pocketewe/internal/transcript"
)

const openPrompt = " Do you want to proceed?\n ❯ 1. Yes\n   2. No\n\n tab to amend · esc to cancel\n"

// heldRecord is a blocked Claude Code pane whose prompt has been read.
func heldRecord(now *time.Time) (*Hub, *record) {
	h := New(nil, "studio", transcript.NewReader("../fakeherdr/testdata/claude"))
	h.now = func() time.Time { return *now }
	a := herdr.Agent{PaneID: "w1:p1", Agent: "claude", AgentStatus: herdr.StatusBlocked, AgentSession: &herdr.AgentSession{Kind: "id", Value: "s1"}}
	r := &record{raw: a, said: herdr.StatusBlocked, changedAt: *now, front: "a prompt"}
	h.records["w1:p1"] = r
	return h, r
}

// Between two queued prompts the screen can show none for a moment. That isn't
// the end of them; with nothing queued it is, at once.
func TestGapBetweenPrompts(t *testing.T) {
	now := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	h, r := heldRecord(&now)
	first := harness.Ask{Session: "s1", Agent: "a", Tool: "Bash", At: now}
	h.Asked("w1:p1", "claude", first)
	h.Asked("w1:p1", "claude", harness.Ask{Session: "s1", Agent: "b", Tool: "Bash", At: now})
	r.ask = &first
	if h.heardLocked(r, herdr.StatusWorking) || !r.held() {
		t.Fatal("herdr's word alone ended the prompt")
	}
	for _, screen := range []string{"", openPrompt, ""} {
		if over := h.settleLocked(r, screen, r.holds); over != (screen == "") || !r.held() {
			t.Fatalf("screen %q: over %t, held %t", screen, over, r.held())
		}
	}
	now = now.Add(goneFor)
	if !h.settleLocked(r, "", r.holds) || r.raw.AgentStatus != herdr.StatusWorking {
		t.Fatalf("still %s with no prompt for %s", r.raw.AgentStatus, goneFor)
	}
	if !h.looksLocked(r) {
		t.Error("the queued one is no longer expected")
	}
	// It comes up late, and herdr still says working.
	if !h.settleLocked(r, openPrompt, r.holds) || !r.held() {
		t.Error("the late one was missed")
	}

	h, r = heldRecord(&now)
	h.heardLocked(r, herdr.StatusWorking)
	if !h.settleLocked(r, "", r.holds) || r.raw.AgentStatus != herdr.StatusWorking {
		t.Error("held with nothing queued")
	}
}

// Working and blocked again is the same prompt only if the screen was read in
// between and showed one. A read from before doesn't tell.
func TestBlockedAgain(t *testing.T) {
	for _, tc := range []struct {
		name string
		read func(h *Hub, r *record, before uint64)
		same bool
	}{
		{"read since", func(h *Hub, r *record, _ uint64) { h.settleLocked(r, openPrompt, r.holds) }, true},
		{"read before", func(h *Hub, r *record, before uint64) { h.settleLocked(r, openPrompt, before) }, false},
		{"not read", func(*Hub, *record, uint64) {}, false},
	} {
		now := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
		h, r := heldRecord(&now)
		before, seq := r.holds, r.pushSeq
		h.heardLocked(r, herdr.StatusWorking)
		tc.read(h, r, before)
		changed := h.heardLocked(r, herdr.StatusBlocked)
		if changed == tc.same || (r.pushSeq == seq) != tc.same || r.raw.AgentStatus != herdr.StatusBlocked {
			t.Errorf("%s: changed %t, seq %d to %d, %s", tc.name, changed, seq, r.pushSeq, r.raw.AgentStatus)
		}
	}
}

// Only a CLI whose prompts are known is held: another's screen can look like a
// dialog while it works.
func TestOthersAreNotHeld(t *testing.T) {
	now := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	h, r := heldRecord(&now)
	r.raw.Agent = "codex"
	if !h.heardLocked(r, herdr.StatusWorking) || r.raw.AgentStatus != herdr.StatusWorking {
		t.Error("held")
	}
}

// A report that was never matched to a prompt ends with the pane's turn at
// asking: it must not pass for, or queue behind, a prompt that comes later.
func TestReportsEndWithTheirPrompts(t *testing.T) {
	for _, late := range []string{"herdr says blocked", "the screen shows it"} {
		now := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
		h, r := heldRecord(&now)
		sess := &harness.Session{Agents: []harness.Agent{{}, {ID: "a"}, {ID: "b"}}}
		ask := func(agent string) {
			h.Asked("w1:p1", "claude", harness.Ask{Session: "s1", Agent: agent, Tool: "Bash", At: now})
		}
		ask("a")
		now = now.Add(time.Minute) // the prompt waited
		h.heardLocked(r, herdr.StatusWorking)
		h.settleLocked(r, "", r.holds)
		now = now.Add(goneFor)
		if !h.settleLocked(r, "", r.holds) || r.raw.AgentStatus != herdr.StatusWorking {
			t.Fatalf("%s: still %s", late, r.raw.AgentStatus)
		}
		now = now.Add(10 * time.Second)
		ask("b")
		if late == "herdr says blocked" {
			h.heardLocked(r, herdr.StatusBlocked)
		} else {
			h.settleLocked(r, openPrompt, r.holds)
		}
		if r.raw.AgentStatus != herdr.StatusBlocked {
			t.Fatalf("%s: %s", late, r.raw.AgentStatus)
		}
		if got := h.asksOf(r.raw, answer.Screen{Kind: answer.KindUnknown}, sess); len(got) != 1 || got[0].Agent != "b" {
			t.Errorf("%s: asks %+v, want b's alone", late, got)
		}
	}
}
