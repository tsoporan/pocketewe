package hub

import (
	"encoding/json"
	"strings"

	"github.com/tsoporan/pocketewe/internal/answer"
	"github.com/tsoporan/pocketewe/internal/harness"
	"github.com/tsoporan/pocketewe/internal/transcript"
)

// pendingFor is what the session knows about the call the prompt on screen
// is for: its exact command, the folder it runs in, and the asking agent's
// own words. The main agent's words never stand in for a subagent's.
func pendingFor(who harness.Asker, s answer.Screen, snap *transcript.Snapshot) answer.Pending {
	var p answer.Pending
	c := who.Call
	if c == nil {
		if s.From.Other {
			return p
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
	if who.Evidence != harness.Ambiguous {
		p.LedHere, p.Description = transcript.Summary(c.Why), c.About
	}
	if c.Kind == harness.Execute && s.Command != "" {
		var in struct {
			Command string `json:"command"`
		}
		_ = json.Unmarshal(c.Input, &in)
		p.Command = in.Command
	}
	return p
}

// asker is who asks as the app shows it.
func asker(who harness.Asker, s answer.Screen, sess *harness.Session) *answer.Asker {
	out := &answer.Asker{Evidence: string(who.Evidence), More: s.Of - s.Pos}
	if who.Evidence == harness.ByScreen {
		switch {
		case s.From.Group != "":
			out.Kind = `"` + s.From.Group + `" workflow`
		case s.From.Agent != "":
			out.Kind = s.From.Agent + " agent"
		case !s.From.Other && len(sess.Agents) == 1:
			out.Main = true // there is nobody else
			you(out, sess.Agents[0])
		}
		return out
	}
	first := who.Agents[0]
	you(out, first)
	if who.Call != nil && who.Evidence != harness.Ambiguous {
		out.Why, out.About = who.Call.Why, who.Call.About
	}
	if first.ID == "" {
		out.Main = true
		return out
	}
	asking, group := map[string]bool{}, first.Group
	for _, a := range who.Agents {
		asking[a.ID] = true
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
		ag := &answer.AskingGroup{Name: g.Name, Phase: first.Phase, Agents: []answer.GroupAgent{}}
		for _, a := range sess.Agents {
			if a.Group != group || a.Phase != first.Phase {
				continue
			}
			state := string(a.State)
			if asking[a.ID] && who.Evidence != harness.Ambiguous {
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
	if a.Name != "" {
		return a.Name
	}
	return strings.TrimSpace(a.Type + " agent")
}
