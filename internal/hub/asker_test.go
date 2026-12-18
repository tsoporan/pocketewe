package hub

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/tsoporan/pocketewe/internal/answer"
	"github.com/tsoporan/pocketewe/internal/harness"
	"github.com/tsoporan/pocketewe/internal/herdr"
	"github.com/tsoporan/pocketewe/internal/transcript"
)

func TestAskerOfWorkflow(t *testing.T) {
	at := time.Date(2026, 12, 18, 9, 2, 0, 0, time.UTC)
	ag := func(id, name string, st harness.State) harness.Agent {
		return harness.Agent{ID: id, Name: name, Type: "workflow-subagent", Group: "r1", Phase: "Build", State: st, Prompt: "Add offline mode", PromptAt: at}
	}
	ui := ag("b", "settings-ui", harness.Working)
	sess := &harness.Session{
		Agents: []harness.Agent{{}, ag("a", "cache", harness.Done), ui, ag("c", "sync", harness.Working), {ID: "d", Name: "review", Group: "r1", Phase: "Check"}},
		Groups: []harness.Group{{ID: "r1", Name: "offline-mode"}},
	}
	call := &harness.Call{Kind: harness.Execute, Input: json.RawMessage(`{"command":"bun add idb-keyval"}`), Cwd: "/home/dev/offline", Why: "It needs IndexedDB. The wrapper is small.", About: "Add it"}
	s := answer.Screen{Command: "bun add idb-keyval", Pos: 1, Of: 3, From: answer.From{Other: true, Group: "offline-mode"}}
	who := harness.Asker{Evidence: harness.ByHook, Agents: []harness.Agent{ui}, Call: call}

	got := asker(who, s, sess)
	if got.Main || got.You != "Add offline mode" || !got.YouAt.Equal(at) || got.Why != call.Why || got.More != 2 || len(got.Agents) != 1 || got.Agents[0].Name != "settings-ui" {
		t.Errorf("asker %+v", got)
	}
	if g := got.Group; g == nil || g.Name != "offline-mode" || g.Phase != "Build" || len(g.Agents) != 3 ||
		g.Agents[0] != (answer.GroupAgent{Name: "cache", State: "done"}) || g.Agents[1].State != "asking" || g.Agents[2].State != "working" {
		t.Errorf("group %+v", g)
	}
	snap := &transcript.Snapshot{Cwd: "/home/dev/main", Pending: &transcript.Pending{LedHere: "The main agent's words.", Command: "make"}}
	if p := pendingFor(who, s, snap); p.Command != "bun add idb-keyval" || p.Cwd != "~/offline" && p.Cwd != "/home/dev/offline" && p.Cwd != transcript.ShortDir("/home/dev/offline") || p.LedHere == "The main agent's words." {
		t.Errorf("pending %+v", p)
	}
	// Nobody knows which subagent: nothing of the main agent's stands in.
	for _, who := range []harness.Asker{{Evidence: harness.ByScreen}, {Evidence: harness.Ambiguous, Agents: []harness.Agent{ui, sess.Agents[3]}}} {
		if p := pendingFor(who, s, snap); p.LedHere != "" || p.Command != "" || p.Cwd != "" {
			t.Errorf("%s: pending %+v", who.Evidence, p)
		}
	}
	if got := asker(harness.Asker{Evidence: harness.ByScreen}, s, sess); got.Kind != `"offline-mode" workflow` || got.Main || got.Known() {
		t.Errorf("by the screen alone: %+v", got)
	}
}

// What a hook reported counts for its own session, and only while the pane is
// blocked or just was.
func TestAsksAreForgotten(t *testing.T) {
	now := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	h := New(nil, "studio", nil)
	h.now = func() time.Time { return now }
	a := herdr.Agent{PaneID: "w1:p1", Agent: "claude", AgentStatus: herdr.StatusBlocked, AgentSession: &herdr.AgentSession{Kind: "id", Value: "s1"}}
	h.records["w1:p1"] = &record{raw: a, changedAt: now.Add(-time.Hour)}
	sess := &harness.Session{Agents: []harness.Agent{{}}}
	ask := func(session string) harness.Ask { return harness.Ask{Session: session, Tool: "Bash", At: now} }
	h.Asked("w1:p1", "claude", ask("s1"))
	h.Asked("w1:p1", "claude", ask("old"))
	h.Asked("w1:p1", "codex", ask("s1"))
	h.Asked("w9:p9", "claude", ask("s1"))
	if got := h.asksOf(a, sess); len(got) != 1 || len(h.asks) != 1 {
		t.Fatalf("asks %+v of %+v", got, h.asks)
	}
	now = now.Add(time.Hour)
	h.dropAsks()
	if len(h.asksOf(a, sess)) != 1 {
		t.Error("forgotten while still blocked")
	}
	h.records["w1:p1"].raw.AgentStatus, h.records["w1:p1"].changedAt = herdr.StatusWorking, now
	h.dropAsks()
	if len(h.asksOf(a, sess)) != 1 {
		t.Error("forgotten at once: the report may be ahead of herdr")
	}
	now = now.Add(asksLinger)
	h.dropAsks()
	if len(h.asks) != 0 {
		t.Error("still there after the pane went on")
	}
}
