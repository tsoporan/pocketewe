// Package harness is a coding agent's session as the app sees it, whichever
// CLI runs it: its agents, the calls they have open, and which of them a
// prompt on the screen is from. Each CLI has an Adapter; everything above it
// is written once and never asks which CLI it is.
package harness

import (
	"encoding/json"
	"time"

	"github.com/tsoporan/pocketewe/internal/answer"
)

// Session is one session now.
type Session struct {
	Agents []Agent // the main agent first, then in the order they started
	Groups []Group
}

// Group is a set of agents started together, such as a workflow run.
type Group struct{ ID, Name string }

// State is what an agent is doing. Whether one with an open call is running
// it or waiting for an OK is not in any CLI's records; the screen says.
type State string

const (
	Working State = "working"
	Done    State = "done"
)

// Agent is the main agent (ID "") or one it started, however deep.
type Agent struct {
	ID, Parent string
	Type       string // the kind of subagent, such as general-purpose
	Name       string // what it was started as: its description or label
	Task       string // the prompt it was given, shortened
	Group      string // Group.ID, "" for none
	Phase      string // the group's phase it belongs to
	State      State
	// Prompt is what you asked that led to this agent, and PromptAt when. For
	// the main agent it is your latest prompt.
	Prompt   string
	PromptAt time.Time
	Open     []Call // calls with no result yet, oldest first
}

// Kind is what a tool call does, in the Agent Client Protocol's words.
type Kind string

const (
	Read    Kind = "read"
	Edit    Kind = "edit"
	Search  Kind = "search"
	Execute Kind = "execute"
	Fetch   Kind = "fetch"
	Other   Kind = "other"
)

// Call is a tool call with no result yet.
type Call struct {
	ID    string // the CLI's own id for it
	Tool  string // the CLI's own name for the tool
	Kind  Kind
	Input json.RawMessage
	Cwd   string
	Why   string // what the agent said just before it, whole; "" if nothing
	About string // the call's own description, when it has one
	At    time.Time
}

// Ask is one request for an OK that a CLI's hook reported.
type Ask struct {
	Session string
	Agent   string // Agent.ID
	Type    string // Agent.Type
	Tool    string
	Input   json.RawMessage
	Cwd     string
	At      time.Time
}

// Adapter reads one CLI.
type Adapter interface {
	// Session reads a session by the CLI's own id for it.
	Session(id string) (*Session, error)
	// Shows reports whether the prompt on screen could be for call c: the
	// same tool, and the same input as far as the screen shows it. s is
	// screen, parsed.
	Shows(screen string, s answer.Screen, c Call) bool
}

// Evidence is how it is known who asks.
type Evidence string

const (
	ByHook    Evidence = "hook"      // the CLI said so
	ByRecords Evidence = "records"   // only one agent has that call open
	Ambiguous Evidence = "ambiguous" // several do; Asker.Agents holds them all
	ByScreen  Evidence = "screen"    // nothing but the screen: can't see who
)

// Asker is who a prompt on the screen is from.
type Asker struct {
	Evidence Evidence
	Agents   []Agent // one for ByHook and ByRecords, several for Ambiguous
	Call     *Call   // nil when no open call fits
}

// Who finds who the prompt on screen is from, by the best evidence there is:
// what the screen says of it, the calls open in the session's records, and
// the asks the CLI's hook reported. It never guesses: a subagent's prompt that
// no open call fits, or whose agent the screen names differently, is ByScreen.
func Who(ad Adapter, screen string, s answer.Screen, sess *Session, asks []Ask) Asker {
	type candidate struct {
		agent  Agent
		call   Call
		hooked bool
	}
	var all []candidate
	groups := map[string]string{}
	if sess != nil {
		for _, g := range sess.Groups {
			groups[g.ID] = g.Name
		}
		for _, a := range sess.Agents {
			for _, c := range a.Open {
				all = append(all, candidate{agent: a, call: c})
			}
		}
	}
	for _, ask := range asks {
		found := false
		for i := range all {
			c := &all[i]
			if !c.hooked && c.agent.ID == ask.Agent && c.call.Tool == ask.Tool && sameJSON(c.call.Input, ask.Input) {
				c.hooked, found = true, true
				break
			}
		}
		if !found { // the records are a moment behind the hook
			all = append(all, candidate{agent: sess.agent(ask.Agent, ask.Type), call: Call{
				Tool: ask.Tool, Kind: Other, Input: ask.Input, Cwd: ask.Cwd, At: ask.At,
			}, hooked: true})
		}
	}

	var fit, main, hooked []candidate
	for _, c := range all {
		if !ad.Shows(screen, s, c.call) || !says(s.From, c.agent, groups[c.agent.Group]) {
			continue
		}
		fit = append(fit, c)
		if c.agent.ID == "" {
			main = append(main, c)
		}
	}
	if !s.From.Other && len(main) > 0 {
		fit = main // a subagent's prompt says it is one
	}
	for _, c := range fit {
		if c.hooked {
			hooked = append(hooked, c)
		}
	}
	ev := ByRecords
	if len(hooked) > 0 {
		fit, ev = hooked, ByHook
	}
	if len(fit) == 0 {
		// A main agent's call can be missing from the records until it is
		// answered. A subagent's is there while it waits, and its prompt says
		// it is one, so a prompt that does neither is the main agent's.
		if !s.From.Other && s.Kind != answer.KindUnknown && sess != nil && len(sess.Agents) > 0 {
			return Asker{Evidence: ByRecords, Agents: sess.Agents[:1]}
		}
		return Asker{Evidence: ByScreen}
	}
	out := Asker{Evidence: ev, Call: &fit[0].call}
	seen := map[string]bool{}
	for _, c := range fit {
		if !seen[c.agent.ID] {
			seen[c.agent.ID] = true
			out.Agents = append(out.Agents, c.agent)
		}
	}
	if len(out.Agents) > 1 {
		out.Evidence = Ambiguous
	}
	return out
}

// says reports whether what the screen says of who asks fits the agent.
func says(f answer.From, a Agent, group string) bool {
	switch {
	case !f.Other:
		return true
	case a.ID == "":
		return false
	case f.Group != "":
		return group == f.Group
	case f.Agent != "":
		return a.Type == f.Agent || a.Name == f.Agent
	}
	return true
}

// agent is the agent with that id, or what the hook says of one the records
// don't have yet. s may be nil.
func (s *Session) agent(id, typ string) Agent {
	if s != nil {
		for _, a := range s.Agents {
			if a.ID == id {
				return a
			}
		}
	}
	return Agent{ID: id, Type: typ, State: Working}
}

func sameJSON(a, b json.RawMessage) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	p, _ := json.Marshal(x) // object keys come out sorted
	q, _ := json.Marshal(y)
	return string(p) == string(q)
}
