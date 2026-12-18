// Package harness is a coding agent's session as the app sees it, whichever
// CLI runs it: its agents, the calls they have open, and which of them a
// prompt on the screen is from. Each CLI has an Adapter; everything above it
// is written once and never asks which CLI it is.
package harness

import (
	"encoding/json"
	"slices"
	"strings"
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
	Said     string // its latest message this turn, whole; "" if it said nothing
	Open     []Call // calls with no result yet, oldest first
	// Closed are the latest calls that have a result, with At its time.
	Closed []Call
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
	// Question is a question to you; the protocol has no word for it.
	Question Kind = "question"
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
	Session string `json:"session"`
	Agent   string `json:"agent,omitempty"` // Agent.ID
	Type    string `json:"type,omitempty"`  // Agent.Type
	Tool    string `json:"tool"`
	Kind    Kind   `json:"kind"`
	About   string `json:"about,omitempty"` // Call.About
	// Subject is what it is about in a few words: the command, the file, the
	// address or the question.
	Subject string          `json:"subject,omitempty"`
	Input   json.RawMessage `json:"input,omitempty"`
	Cwd     string          `json:"cwd,omitempty"`
	At      time.Time       `json:"at"`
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
	Call     *Call   // the one call it is for; nil when that isn't certain
	Cwd      string  // where it runs, when every call that fits agrees
	Asks     []*Ask  // the hook's reports that fit it: one when that is certain
}

// Who finds who the prompt on screen is from, by the best evidence there is:
// what the screen says of it, the calls open in the session's records, and
// the asks the CLI's hook reported. It never guesses: a subagent's prompt that
// no open call fits, or whose agent the screen names differently, is ByScreen.
func Who(ad Adapter, screen string, s answer.Screen, sess *Session, asks []Ask) Asker {
	type candidate struct {
		agent Agent
		call  Call
		ask   *Ask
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
	for i := range asks {
		ask, found := &asks[i], false
		for i := range all {
			c := &all[i]
			if c.ask == nil && c.agent.ID == ask.Agent && ask.Is(c.call) {
				c.ask, found = ask, true
				break
			}
		}
		if !found { // the records are a moment behind the hook
			all = append(all, candidate{agent: sess.agent(ask.Agent, ask.Type), call: Call{
				Tool: ask.Tool, Kind: ask.Kind, Input: ask.Input, Cwd: ask.Cwd, About: ask.About, At: ask.At,
			}, ask: ask})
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
		if c.ask != nil {
			hooked = append(hooked, c)
		}
	}
	// A report counts only when no other agent has the same call open: that one
	// could be waiting too, its report lost.
	ev := ByRecords
	if len(hooked) > 0 && !slices.ContainsFunc(fit, func(c candidate) bool { return c.ask == nil && c.agent.ID != hooked[0].agent.ID }) {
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
	out := Asker{Evidence: ev, Call: &fit[0].call, Cwd: fit[0].call.Cwd}
	seen := map[string]bool{}
	for _, c := range fit {
		if c.ask != nil {
			out.Asks = append(out.Asks, c.ask)
		}
		if !seen[c.agent.ID] {
			seen[c.agent.ID] = true
			out.Agents = append(out.Agents, c.agent)
		}
	}
	if len(out.Agents) > 1 {
		out.Evidence = Ambiguous
	}
	for _, c := range fit[1:] {
		if c.call.Cwd != out.Cwd {
			out.Cwd = ""
		}
		if len(out.Agents) > 1 || !sameJSON(c.call.Input, fit[0].call.Input) {
			out.Call = nil // which one is up, the screen can't tell
		}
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
		return named(f.Group, group)
	case f.Agent != "":
		return named(f.Agent, a.Type) || named(f.Agent, a.Name)
	}
	return true
}

// named reports whether shown is name, or the start of it: a narrow screen cuts
// a long one ("rebuild-the-offline-son…").
func named(shown, name string) bool {
	if start, cut := strings.CutSuffix(shown, "…"); cut {
		return strings.HasPrefix(name, start)
	}
	return shown == name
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

// Is reports whether the report is of call c.
func (a Ask) Is(c Call) bool { return a.Tool == c.Tool && sameJSON(a.Input, c.Input) }

// Over reports whether the records show the report's call got its result, or
// its agent ended. While a call runs the records can't tell that it was
// allowed; that its prompt left the screen does.
func (a Ask) Over(sess *Session) bool {
	for _, ag := range sess.Agents {
		if ag.ID != a.Agent {
			continue
		}
		for _, c := range ag.Closed {
			if c.At.After(a.At) && a.Is(c) {
				return true
			}
		}
		return ag.ID != "" && ag.State == Done
	}
	return false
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
