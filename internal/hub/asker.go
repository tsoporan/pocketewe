package hub

import (
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/tsoporan/pocketewe/internal/answer"
	"github.com/tsoporan/pocketewe/internal/harness"
	"github.com/tsoporan/pocketewe/internal/herdr"
	"github.com/tsoporan/pocketewe/internal/transcript"
)

// pendingFor is what the session knows about the call the prompt on screen
// is for: its exact command, the folder it runs in, and the asking agent's
// own words. The main agent's words never stand in for a subagent's.
func pendingFor(who harness.Asker, s answer.Screen, snap *transcript.Snapshot) answer.Pending {
	var p answer.Pending
	c := who.Call
	if c == nil {
		if s.From.Other || who.Evidence == harness.Ambiguous {
			if who.Cwd != "" {
				p.Cwd = transcript.ShortDir(who.Cwd)
			}
			return p // beyond that the screen's own words are all there is
		}
		if snap.Pending != nil && who.Evidence == harness.ByScreen {
			p.LedHere = snap.Pending.LedHere // as for a CLI without an adapter
		}
		if snap.Cwd != "" {
			p.Cwd = transcript.ShortDir(snap.Cwd)
		}
		return p
	}
	if c.Cwd != "" {
		p.Cwd = transcript.ShortDir(c.Cwd)
	}
	p.LedHere, p.Description = transcript.Summary(c.Why), c.About
	if c.Kind == harness.Execute && s.Command != "" {
		var in struct {
			Command string `json:"command"`
		}
		_ = json.Unmarshal(c.Input, &in)
		p.Command = in.Command
	}
	return p
}

// asker is who asks as the app shows it. asks are the hook's reports, which
// tell of those waiting behind the prompt on screen too.
func asker(who harness.Asker, s answer.Screen, sess *harness.Session, asks []harness.Ask) *answer.Asker {
	out := &answer.Asker{Evidence: string(who.Evidence), More: s.Of - s.Pos}
	if who.Evidence == harness.ByScreen {
		switch {
		case s.From.Group != "":
			out.Kind = `"` + answer.PlainName(s.From.Group) + `" workflow`
		case s.From.Agent != "":
			out.Kind = answer.PlainName(s.From.Agent) + " agent"
		case !s.From.Other && len(sess.Agents) == 1:
			out.Main = true // there is nobody else
			you(out, sess.Agents[0])
		}
		return out
	}
	first := who.Agents[0]
	you(out, first)
	if who.Call != nil {
		out.Why, out.About = who.Call.Why, who.Call.About
	}
	if out.Why == "" && who.Evidence != harness.Ambiguous {
		out.Said = first.Said
	}
	if first.ID == "" {
		out.Main = true
		return out
	}
	asking, group := map[string]bool{}, first.Group
	for _, ask := range asks {
		asking[ask.Agent] = true
	}
	for _, a := range who.Agents {
		if who.Evidence != harness.Ambiguous {
			asking[a.ID] = true
		}
		out.Agents = append(out.Agents, answer.AskingAgent{Name: agentName(a), Type: a.Type, Task: a.Task})
		if a.Group != first.Group || a.Phase != first.Phase {
			group = ""
		}
		if !a.PromptAt.Equal(first.PromptAt) {
			out.You, out.YouAt = "", nil
		}
	}
	for _, g := range sess.Groups {
		if g.ID != group || group == "" {
			continue
		}
		ag := &answer.AskingGroup{Name: answer.PlainName(g.Name), Phase: answer.PlainName(first.Phase), Agents: []answer.GroupAgent{}}
		for _, a := range sess.Agents {
			if a.Group != group || a.Phase != first.Phase {
				continue
			}
			state := string(a.State)
			if asking[a.ID] {
				state = "asking"
			}
			ag.Agents = append(ag.Agents, answer.GroupAgent{Name: agentName(a), State: state})
		}
		out.Group = ag
	}
	return out
}

func you(out *answer.Asker, a harness.Agent) {
	if a.Prompt != "" {
		at := a.PromptAt
		out.You, out.YouAt = a.Prompt, &at
	}
}

// agentName is what a subagent is called: its own name, else its kind.
func agentName(a harness.Agent) string {
	if name := answer.PlainName(a.Name); name != "" {
		return name
	}
	return strings.TrimSpace(answer.PlainName(a.Type) + " agent")
}

const (
	// asksMax bounds the asks kept per pane.
	asksMax = 64
	// asksLinger is how long an ask outlives its pane being blocked. A report
	// can come a moment before herdr sees the prompt.
	asksLinger = 5 * time.Second
)

// Asked takes what an agent's own hook reported: it is about to ask for an OK.
// It only says who asks; that a prompt is up, the screen says.
func (h *Hub) Asked(paneID, kind string, ask harness.Ask) {
	h.mu.Lock()
	defer h.mu.Unlock()
	r := h.records[paneID]
	if r == nil || r.raw.Agent != kind {
		return
	}
	asks := append(h.asks[paneID], ask)
	h.asks[paneID] = asks[max(len(asks)-asksMax, 0):]
	if pw := h.watched[paneID]; pw != nil {
		pw.wakeDetail()
	} else {
		h.kickAsks()
	}
}

// asksOf are the asks reported for the agent's session sess that can still be
// waiting, with s on screen. One that is over must not pass for the next: an
// identical prompt would then be said to be the wrong agent's.
func (h *Hub) asksOf(a herdr.Agent, s answer.Screen, sess *harness.Session) []harness.Ask {
	h.mu.Lock()
	defer h.mu.Unlock()
	var since time.Time
	if r := h.records[a.PaneID]; r != nil {
		// A screen that can't be read for a moment says nothing of its prompt.
		if s.Kind != answer.KindUnknown && r.askPrompt != answer.PromptID(a.PaneID, s) {
			h.retireAskLocked(r)
		}
		if r.seenChange {
			since = r.changedAt.Add(-asksLinger)
		}
	}
	asks := slices.DeleteFunc(h.asks[a.PaneID], func(ask harness.Ask) bool { return ask.At.Before(since) || ask.Over(sess) })
	h.setAsksLocked(a.PaneID, asks)
	var out []harness.Ask
	for _, ask := range asks {
		if a.AgentSession != nil && ask.Session == a.AgentSession.Value {
			out = append(out, ask)
		}
	}
	return out
}

func (h *Hub) setAsksLocked(pane string, asks []harness.Ask) {
	if len(asks) == 0 {
		delete(h.asks, pane)
		return
	}
	h.asks[pane] = asks
}

// retireAskLocked forgets the ask of the prompt that was last on r's screen:
// it was answered. Callers hold h.mu.
func (h *Hub) retireAskLocked(r *record) {
	pane, ask := r.raw.PaneID, r.ask
	if ask == nil {
		return
	}
	r.ask, r.askPrompt = nil, ""
	i := slices.IndexFunc(h.asks[pane], func(o harness.Ask) bool { return o.Agent == ask.Agent && o.At.Equal(ask.At) && o.Tool == ask.Tool })
	if i >= 0 {
		h.setAsksLocked(pane, slices.Delete(h.asks[pane], i, i+1))
	}
}

// dropAsks forgets the asks of panes that are gone or no longer blocked.
func (h *Hub) dropAsks() {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.now()
	for pane, asks := range h.asks {
		r := h.records[pane]
		if r != nil && (r.raw.AgentStatus == herdr.StatusBlocked || now.Sub(r.changedAt) < asksLinger || now.Sub(asks[len(asks)-1].At) < asksLinger) {
			continue
		}
		delete(h.asks, pane)
	}
}
