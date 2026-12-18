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

	got := asker(who, s, sess, nil)
	if got.Main || got.You != "Add offline mode" || !got.YouAt.Equal(at) || got.Why != call.Why || got.More != 2 || len(got.Agents) != 1 || got.Agents[0].Name != "settings-ui" {
		t.Errorf("asker %+v", got)
	}
	if g := got.Group; g == nil || g.Name != "offline-mode" || g.Phase != "Build" || len(g.Agents) != 3 ||
		g.Agents[0] != (answer.GroupAgent{Name: "cache", State: "done"}) || g.Agents[1].State != "asking" || g.Agents[2].State != "working" {
		t.Errorf("group %+v", g)
	}
	quiet, said := *call, ui
	quiet.Why, said.Said = "", "I looked at the storage code first."
	if got := asker(harness.Asker{Evidence: harness.ByHook, Agents: []harness.Agent{said}, Call: &quiet}, s, sess, nil); got.Why != "" || got.Said != said.Said {
		t.Errorf("without a why: %+v", got)
	}
	if g := asker(who, s, sess, []harness.Ask{{Agent: "c"}}).Group; g.Agents[2].State != "asking" {
		t.Errorf("sync waits behind it: %+v", g.Agents)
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
	if got := asker(harness.Asker{Evidence: harness.ByScreen}, s, sess, nil); got.Kind != `"offline-mode" workflow` || got.Main || got.Known() {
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
	if got := h.asksOf(a, answer.Screen{Kind: answer.KindUnknown}, sess); len(got) != 1 || len(h.asks) != 1 {
		t.Fatalf("asks %+v of %+v", got, h.asks)
	}
	now = now.Add(time.Hour)
	h.dropAsks()
	if len(h.asksOf(a, answer.Screen{Kind: answer.KindUnknown}, sess)) != 1 {
		t.Error("forgotten while still blocked")
	}
	h.records["w1:p1"].raw.AgentStatus, h.records["w1:p1"].changedAt = herdr.StatusWorking, now
	h.dropAsks()
	if len(h.asksOf(a, answer.Screen{Kind: answer.KindUnknown}, sess)) != 1 {
		t.Error("forgotten at once: the report may be ahead of herdr")
	}
	now = now.Add(asksLinger)
	h.dropAsks()
	if len(h.asks) != 0 {
		t.Error("still there after the pane went on")
	}
}

// An answered ask must not pass for the next, identical prompt: the report of
// the first ends when the second comes up, before anyone is named.
func TestAnsweredAskDoesNotClaimTheNext(t *testing.T) {
	now := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	h := New(nil, "studio", nil)
	h.now = func() time.Time { return now }
	a := herdr.Agent{PaneID: "w1:p1", Agent: "claude", AgentStatus: herdr.StatusBlocked, AgentSession: &herdr.AgentSession{Kind: "id", Value: "s1"}}
	r := &record{raw: a, changedAt: now}
	h.records["w1:p1"] = r
	input := json.RawMessage(`{"command":"make"}`)
	open := []harness.Call{{ID: "c", Tool: "Bash", Input: input}}
	sess := &harness.Session{Agents: []harness.Agent{{}, {ID: "x", Open: open}, {ID: "y", Open: open}}}
	h.Asked("w1:p1", "claude", harness.Ask{Session: "s1", Agent: "x", Tool: "Bash", Input: input, At: now})

	first := answer.Screen{Kind: answer.KindPermission, Command: "make", Pos: 1, Of: 2}
	if got := h.asksOf(a, first, sess); len(got) != 1 {
		t.Fatalf("asks %+v", got)
	}
	ask := h.asks["w1:p1"][0]
	h.askedLocked(r, askRead{q: &answer.Question{Kind: answer.KindPermission, Prompt: answer.PromptID("w1:p1", first)}, ask: &ask})
	if got := h.asksOf(a, answer.Screen{Kind: answer.KindUnknown}, sess); len(got) != 1 {
		t.Error("a screen that couldn't be read ended the ask")
	}
	if got := h.asksOf(a, first, sess); len(got) != 1 {
		t.Error("the same prompt, read again, ended the ask")
	}
	next := first
	next.Pos = 2
	if got := h.asksOf(a, next, sess); len(got) != 0 {
		t.Errorf("the answered ask is still there: %+v", got)
	}
	// Neither does one from before the pane was last unblocked.
	h.Asked("w1:p1", "claude", harness.Ask{Session: "s1", Agent: "x", Tool: "Bash", Input: input, At: now})
	now = now.Add(time.Minute)
	r.seenChange, r.changedAt = true, now
	if got := h.asksOf(a, next, sess); len(got) != 0 {
		t.Errorf("an ask of an earlier prompt: %+v", got)
	}
}

// A prompt with lines hidden is for a command only when no other fits it.
func TestWholeCommand(t *testing.T) {
	const a, b = "make clean\nmake\nls dist", "make clean\nmake\nrm -rf src"
	s := answer.Screen{Command: "make clean\nmake", Hidden: 1}
	open := func(t string) transcript.Command { return transcript.Command{Text: t, Open: true} }
	done := func(t string) transcript.Command { return transcript.Command{Text: t} }
	for name, c := range map[string]struct {
		commands []transcript.Command
		want     string
	}{
		"the one waiting":               {[]transcript.Command{done("ls"), open(a)}, a},
		"not the last call":             {[]transcript.Command{open(a), open("ls")}, a},
		"two waiting":                   {[]transcript.Command{open(a), open(b)}, ""},
		"another like it ran":           {[]transcript.Command{done(b), open(a)}, ""},
		"the same again":                {[]transcript.Command{done(a), open(a)}, a},
		"only one that ran":             {[]transcript.Command{done(a), open("ls")}, ""},
		"none that fits":                {[]transcript.Command{open("make clean\nmake")}, ""},
		"nothing in the session so far": {nil, ""},
	} {
		got, ok := wholeCommand(s, c.commands)
		if ok != (c.want != "") || ok && got.Text != c.want {
			t.Errorf("%s: %q, %v", name, got.Text, ok)
		}
	}
}
