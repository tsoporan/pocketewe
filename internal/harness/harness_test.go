package harness

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/tsoporan/pocketewe/internal/answer"
)

// shell is an adapter whose prompts show the command and nothing else.
type shell struct{}

func (shell) Session(string) (*Session, error) { return nil, nil }
func (shell) Shows(_ string, s answer.Screen, c Call) bool {
	var in struct {
		Command string `json:"command"`
	}
	_ = json.Unmarshal(c.Input, &in)
	return s.Command == in.Command
}

func cmd(s string) json.RawMessage {
	b, _ := json.Marshal(map[string]string{"command": s})
	return b
}

func TestWho(t *testing.T) {
	open := func(id, c string) []Call { return []Call{{ID: id, Tool: "Bash", Input: cmd(c)}} }
	agent := func(id, typ, group, c string) Agent {
		return Agent{ID: id, Name: "name-" + id, Type: typ, Group: group, Open: open("call-"+id, c)}
	}
	main := Agent{Open: open("call-main", "make")}
	from := answer.From{Other: true, Agent: "general-purpose"}
	ask := func(id, c string) Ask { return Ask{Agent: id, Type: "general-purpose", Tool: "Bash", Input: cmd(c)} }
	groups := []Group{{ID: "r1", Name: "offline"}, {ID: "r2", Name: "docs"}}
	for _, tc := range []struct {
		name   string
		screen answer.Screen
		agents []Agent
		asks   []Ask
		ev     Evidence
		who    []string
		call   string
	}{
		{"the one with that command", answer.Screen{Command: "left", From: from},
			[]Agent{main, agent("a", "general-purpose", "", "left"), agent("b", "general-purpose", "", "right")}, nil, ByRecords, []string{"a"}, "call-a"},
		{"the hook confirms it", answer.Screen{Command: "left", From: from},
			[]Agent{main, agent("a", "general-purpose", "", "left"), agent("b", "general-purpose", "", "right")},
			[]Ask{ask("b", "right"), ask("a", "left")}, ByHook, []string{"a"}, "call-a"},
		{"two have the same open, one reported", answer.Screen{Command: "same", From: from},
			[]Agent{main, agent("a", "general-purpose", "", "same"), agent("b", "general-purpose", "", "same")},
			[]Ask{ask("b", "same")}, Ambiguous, []string{"a", "b"}, ""},
		{"two ask for the same", answer.Screen{Command: "same", From: from},
			[]Agent{main, agent("a", "general-purpose", "", "same"), agent("b", "general-purpose", "", "same")},
			[]Ask{ask("b", "same"), ask("a", "same")}, Ambiguous, []string{"a", "b"}, ""},
		{"two might, and no hook", answer.Screen{Command: "same", From: from},
			[]Agent{main, agent("a", "general-purpose", "", "same"), agent("b", "general-purpose", "", "same")}, nil, Ambiguous, []string{"a", "b"}, ""},
		{"the type on screen tells them apart", answer.Screen{Command: "same", From: from},
			[]Agent{main, agent("a", "general-purpose", "", "same"), agent("b", "Explore", "", "same")}, nil, ByRecords, []string{"a"}, "call-a"},
		{"so does the workflow", answer.Screen{Command: "same", From: answer.From{Other: true, Group: "docs"}},
			[]Agent{main, agent("a", "w", "r1", "same"), agent("b", "w", "r2", "same")}, nil, ByRecords, []string{"b"}, "call-b"},
		{"a name the screen cut short", answer.Screen{Command: "same", From: answer.From{Other: true, Group: "off…"}},
			[]Agent{main, agent("a", "w", "r1", "same"), agent("b", "w", "r2", "same")}, nil, ByRecords, []string{"a"}, "call-a"},
		{"a kind the screen cut short", answer.Screen{Command: "same", From: answer.From{Other: true, Agent: "general-p…"}},
			[]Agent{main, agent("a", "general-purpose", "", "same"), agent("b", "Explore", "", "same")}, nil, ByRecords, []string{"a"}, "call-a"},
		{"the main agent, though a subagent runs the same", answer.Screen{Command: "make"},
			[]Agent{main, agent("a", "general-purpose", "", "make")}, nil, ByRecords, []string{""}, "call-main"},
		{"a subagent's prompt is never the main agent's", answer.Screen{Command: "make", From: from}, []Agent{main}, nil, ByScreen, nil, ""},
		{"the main agent's call isn't recorded yet", answer.Screen{Kind: answer.KindPermission, Command: "new"},
			[]Agent{main, agent("a", "general-purpose", "", "left")}, nil, ByRecords, []string{""}, ""},
		{"a prompt nobody has read", answer.Screen{Kind: answer.KindUnknown}, []Agent{main}, nil, ByScreen, nil, ""},
		{"the screen wins over the hook", answer.Screen{Command: "other", From: from},
			[]Agent{main, agent("a", "general-purpose", "", "left")}, []Ask{ask("a", "left")}, ByScreen, nil, ""},
		{"the records are behind", answer.Screen{Command: "new", From: from}, []Agent{main}, []Ask{ask("z", "new")}, ByHook, []string{"z"}, ""},
	} {
		got := Who(shell{}, "", tc.screen, &Session{Agents: tc.agents, Groups: groups}, tc.asks)
		var ids []string
		for _, a := range got.Agents {
			ids = append(ids, a.ID)
		}
		call := ""
		if got.Call != nil {
			call = got.Call.ID
		}
		if got.Evidence != tc.ev || !slices.Equal(ids, tc.who) || call != tc.call {
			t.Errorf("%s: %s %q %q, want %s %q %q", tc.name, got.Evidence, ids, call, tc.ev, tc.who, tc.call)
		}
	}
	if got := Who(shell{}, "", answer.Screen{Command: "x", From: from}, nil, []Ask{ask("z", "x")}); got.Evidence != ByHook || got.Agents[0].Type != "general-purpose" {
		t.Errorf("no session: %+v", got)
	}
}

func TestAskOver(t *testing.T) {
	at := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	ask := Ask{Agent: "a", Tool: "Bash", Input: cmd("same"), At: at}
	closed := func(c string, when time.Time) []Call { return []Call{{Tool: "Bash", Input: cmd(c), At: when}} }
	for name, tc := range map[string]struct {
		agent Agent
		want  bool
	}{
		"still waiting":             {Agent{ID: "a", State: Working}, false},
		"it got its result":         {Agent{ID: "a", Closed: closed("same", at.Add(time.Second))}, true},
		"another call did":          {Agent{ID: "a", Closed: closed("other", at.Add(time.Second))}, false},
		"the same one, before":      {Agent{ID: "a", Closed: closed("same", at.Add(-time.Second))}, false},
		"the agent ended":           {Agent{ID: "a", State: Done}, true},
		"another agent's same call": {Agent{ID: "b", Closed: closed("same", at.Add(time.Second))}, false},
	} {
		if got := ask.Over(&Session{Agents: []Agent{{State: Done}, tc.agent}}); got != tc.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
