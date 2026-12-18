package transcript

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tsoporan/pocketewe/internal/answer"
	"github.com/tsoporan/pocketewe/internal/harness"
)

// team writes invented session files in Claude Code's layout.
type team struct {
	t    *testing.T
	dir  string // the project dir
	id   string
	tick int
}

func newTeam(t *testing.T) (*team, *Claude) {
	dir := t.TempDir()
	tm := &team{t: t, dir: filepath.Join(dir, "projects", "-home-dev-src-web"), id: "0f3c9a2e-7b41-4d6a-9e10-0000000000aa"}
	return tm, NewClaude(NewReader(dir))
}

func (tm *team) add(name string, rec map[string]any) {
	tm.t.Helper()
	p := filepath.Join(tm.dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		tm.t.Fatal(err)
	}
	fh, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		tm.t.Fatal(err)
	}
	defer fh.Close()
	tm.tick++
	if rec["timestamp"] == nil && rec["type"] != nil {
		rec["timestamp"] = time.Date(2026, 12, 18, 9, 0, tm.tick, 0, time.UTC).Format(time.RFC3339Nano)
		rec["cwd"] = "/home/dev/src/web"
		rec["isSidechain"] = strings.Contains(name, "agent-")
	}
	b, _ := json.Marshal(rec)
	if _, err := fh.Write(append(b, '\n')); err != nil {
		tm.t.Fatal(err)
	}
}

func (tm *team) main() string { return tm.id + ".jsonl" }
func (tm *team) agent(id string) string {
	return filepath.Join(tm.id, "subagents", "agent-"+id+".jsonl")
}
func (tm *team) inRun(run, id string) string {
	return filepath.Join(tm.id, "subagents", "workflows", run, "agent-"+id+".jsonl")
}
func (tm *team) meta(file string, m map[string]any) {
	p := strings.TrimSuffix(file, ".jsonl") + ".meta.json"
	os.Remove(filepath.Join(tm.dir, p))
	tm.add(p, m)
}

func prompt(text string) map[string]any {
	return map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": text}}
}
func says(text string) map[string]any {
	return assistant("tool_use", map[string]any{"type": "text", "text": text})
}
func ends(text string) map[string]any {
	return assistant("end_turn", map[string]any{"type": "text", "text": text})
}
func calls(id, tool string, input map[string]any) map[string]any {
	return assistant("tool_use", map[string]any{"type": "tool_use", "id": id, "name": tool, "input": input})
}
func assistant(stop string, block map[string]any) map[string]any {
	return map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "stop_reason": stop, "content": []any{block}}}
}
func result(id, text string, extra map[string]any) map[string]any {
	return map[string]any{"type": "user", "toolUseResult": extra, "message": map[string]any{"role": "user",
		"content": []any{map[string]any{"type": "tool_result", "tool_use_id": id, "content": text}}}}
}

func (tm *team) read(c *Claude) *harness.Session {
	tm.t.Helper()
	s, err := c.Session(tm.id)
	if err != nil {
		tm.t.Fatal(err)
	}
	return s
}

func byID(s *harness.Session, id string) harness.Agent {
	for _, a := range s.Agents {
		if a.ID == id {
			return a
		}
	}
	return harness.Agent{Name: "missing " + id}
}

// A background agent waits while the main agent has gone on to your next
// prompt: the agent still goes back to the prompt that started it.
func TestClaudeSubagentWaits(t *testing.T) {
	tm, c := newTeam(t)
	tm.add(tm.main(), prompt("Add offline mode"))
	tm.add(tm.main(), calls("toolu_spawn", "Agent", map[string]any{"description": "store songs", "prompt": "…"}))
	tm.add(tm.main(), result("toolu_spawn", "started", nil))
	tm.add(tm.main(), ends("It's on its way."))
	tm.add(tm.main(), prompt("And what about the docs?"))

	f := tm.agent("a1")
	tm.meta(f, map[string]any{"agentType": "general-purpose", "description": "store songs", "toolUseId": "toolu_spawn"})
	tm.add(f, prompt("Build the settings toggle\nand store songs for offline use"))
	tm.add(f, says("Let me look first."))
	tm.add(f, calls("toolu_look", "Read", map[string]any{"file_path": "/home/dev/src/web/package.json"}))
	tm.add(f, result("toolu_look", "{}", nil))
	tm.add(f, says("Storing songs needs IndexedDB.\n\nidb-keyval is a tiny wrapper."))
	tm.add(f, calls("toolu_add", "Bash", map[string]any{"command": "bun add idb-keyval", "description": "Add the wrapper"}))

	s := tm.read(c)
	if len(s.Agents) != 2 || s.Agents[0].ID != "" || s.Agents[0].Prompt != "And what about the docs?" {
		t.Fatalf("session %+v", s)
	}
	a := byID(s, "a1")
	if a.Name != "store songs" || a.Type != "general-purpose" || a.State != harness.Working ||
		a.Task != "Build the settings toggle and store songs for offline use" || a.Prompt != "Add offline mode" {
		t.Errorf("agent %+v", a)
	}
	if len(a.Open) != 1 {
		t.Fatalf("open %+v", a.Open)
	}
	if o := a.Open[0]; o.ID != "toolu_add" || o.Kind != harness.Execute || o.About != "Add the wrapper" ||
		o.Why != "Storing songs needs IndexedDB.\n\nidb-keyval is a tiny wrapper." || o.Cwd != "/home/dev/src/web" {
		t.Errorf("call %+v", o)
	}

	// It's allowed and goes on without a word: what it said before isn't why.
	tm.add(f, result("toolu_add", "installed", nil))
	tm.add(f, calls("toolu_test", "Bash", map[string]any{"command": "bun test"}))
	if a = byID(tm.read(c), "a1"); len(a.Open) != 1 || a.Open[0].ID != "toolu_test" || a.Open[0].Why != "" {
		t.Errorf("after the result: %+v", a.Open)
	}
	tm.add(f, result("toolu_test", "ok", nil))
	tm.add(f, ends("Done."))
	if a = byID(tm.read(c), "a1"); a.State != harness.Done || len(a.Open) != 0 {
		t.Errorf("after its last words: %+v", a)
	}
}

const harnessTask = "[Workflow harness — computed task] The task text below was computed at runtime. The computed task text follows:\n  "

func TestClaudeWorkflow(t *testing.T) {
	tm, c := newTeam(t)
	tm.add(tm.main(), prompt("Add offline mode. Use a workflow."))
	tm.add(tm.main(), calls("toolu_wf", "Workflow", map[string]any{"scriptPath": "/home/dev/wf.js"}))
	tm.add(tm.main(), result("toolu_wf", "launched", map[string]any{"runId": "wf_1", "workflowName": "offline-mode"}))
	for i, label := range []string{"cache", "settings-ui"} {
		f := tm.inRun("wf_1", fmt.Sprintf("b%d", i))
		tm.meta(f, map[string]any{"agentType": "workflow-subagent", "description": label, "workflowPhase": "Build"})
		tm.add(f, prompt("[Workflow harness — user request] The harness relays the user request:\n  Add offline mode."))
		tm.add(f, prompt(harnessTask+"Build the "+label+"\n  part."))
	}
	tm.add(tm.inRun("wf_1", "b0"), ends("The cache is in."))
	tm.add(tm.inRun("wf_1", "b1"), calls("toolu_q", "Bash", map[string]any{"command": "bun add idb-keyval"}))
	// One of its agents started its own.
	n := tm.agent("n1")
	tm.meta(n, map[string]any{"agentType": "Explore", "description": "find the store", "toolUseId": "toolu_x", "parentAgentId": "b1"})
	tm.add(n, prompt("Find the store"))

	s := tm.read(c)
	if len(s.Groups) != 1 || s.Groups[0] != (harness.Group{ID: "wf_1", Name: "offline-mode"}) {
		t.Errorf("groups %+v", s.Groups)
	}
	cache, ui := byID(s, "b0"), byID(s, "b1")
	if cache.State != harness.Done || ui.State != harness.Working || ui.Name != "settings-ui" || ui.Phase != "Build" || ui.Group != "wf_1" {
		t.Errorf("cache %+v\nui %+v", cache, ui)
	}
	if ui.Task != "Build the settings-ui part." || ui.Prompt != "Add offline mode. Use a workflow." || len(ui.Open) != 1 {
		t.Errorf("ui %+v", ui)
	}
	if nested := byID(s, "n1"); nested.Parent != "b1" || nested.Prompt != ui.Prompt {
		t.Errorf("nested %+v", nested)
	}
}

func TestSideTask(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"Find the\nstore", "Find the store"},
		{"[Workflow harness — user request] The harness relays:\n  Add it.", ""},
		{harnessTask + "Build it.\n  Then test it.", "Build it. Then test it."},
		{"\n<fork-boilerplate>\nHard rules: …\n</fork-boilerplate>\n\nYour directive: Check the docs", "Check the docs"},
	} {
		if got := sideTask(c.in); got != c.want {
			t.Errorf("%q: %q", c.in, got)
		}
	}
}

// A file longer than sideTail is read at its ends only: the task, and the
// call it waits on.
func TestClaudeLongSubagent(t *testing.T) {
	tm, c := newTeam(t)
	tm.add(tm.main(), prompt("Look into the leak"))
	f := tm.agent("a1")
	tm.meta(f, map[string]any{"agentType": "general-purpose", "description": "soak test"})
	tm.add(f, prompt("Run the soak test"))
	tm.add(f, calls("toolu_old", "Bash", map[string]any{"command": "sleep 1"})) // its result is past the cut
	big := strings.Repeat("x", 300<<10)
	for i := range 6 {
		id := fmt.Sprintf("toolu_%d", i)
		tm.add(f, calls(id, "Bash", map[string]any{"command": "soak"}))
		tm.add(f, result(id, big, nil))
	}
	tm.add(f, says("It grew again."))
	tm.add(f, calls("toolu_last", "Bash", map[string]any{"command": "kill -USR1 42"}))
	a := byID(tm.read(c), "a1")
	if a.Task != "Run the soak test" || len(a.Open) != 1 || a.Open[0].ID != "toolu_last" || a.Open[0].Why != "It grew again." {
		t.Errorf("agent %+v", a)
	}
	if m := c.teams[tm.id]["a1"]; m.started.IsZero() {
		t.Error("no start time")
	}
}

func TestClaudeFinishedIsNotRead(t *testing.T) {
	tm, c := newTeam(t)
	tm.add(tm.main(), prompt("Go"))
	f := tm.agent("a1")
	tm.meta(f, map[string]any{"agentType": "Explore", "description": "look", "finished": true})
	tm.add(f, calls("toolu_dead", "Bash", map[string]any{"command": "ls"}))
	if a := byID(tm.read(c), "a1"); a.State != harness.Done || a.Open != nil {
		t.Errorf("agent %+v", a)
	}
}

func TestClaudeShows(t *testing.T) {
	_, c := newTeam(t)
	for _, tc := range []struct {
		screen, tool, input string
		want                bool
	}{
		{"claude-bash-queued.txt", "Bash", `{"command":"mkdir -p cache"}`, true},
		{"claude-bash-queued.txt", "Bash", `{"command":"mkdir -p cache2"}`, false},
		{"claude-bash-wrapped.txt", "Bash", `{"command":"ls"}`, false},
		{"claude-bash-queued.txt", "Write", `{"file_path":"/home/dev/cache"}`, false},
		{"claude-edit.txt", "Edit", `{"file_path":"/home/dev/src/web/notes.md"}`, true},
		{"claude-edit.txt", "Edit", `{"file_path":"/home/dev/src/web/other.md"}`, false},
		{"claude-write.txt", "Write", `{"file_path":"/home/dev/hello.md"}`, true},
		{"claude-read.txt", "Read", `{"file_path":"/home/dev/outside.txt"}`, true},
		{"claude-fetch.txt", "WebFetch", `{"url":"https://example.com/"}`, true},
		{"claude-fetch.txt", "Agent", `{"description":"fetch"}`, false},
		{"claude-workflow.txt", "Workflow", `{"scriptPath":"/home/dev/wf.js"}`, true},
		{"claude-workflow.txt", "Agent", `{"description":"x"}`, false},
		{"ask2-single.txt", "Bash", `{"command":"ls"}`, false},
	} {
		b, err := os.ReadFile("../answer/testdata/" + tc.screen)
		if err != nil {
			t.Fatal(err)
		}
		s := string(b)
		if got := c.Shows(s, answer.Parse(s), harness.Call{Tool: tc.tool, Input: json.RawMessage(tc.input)}); got != tc.want {
			t.Errorf("%s for %s %s: %v", tc.screen, tc.tool, tc.input, got)
		}
	}
	ask := "────────\n  Ask · Colour\n\n  Which colour goes on the\n  settings button?\n  ❯ 1. Red\n       Warm\n    2. Blue\n       Cool\n    3. Type something else\n\n  ↑/↓ to navigate · enter to select · esc to cancel\n"
	for q, want := range map[string]bool{"Which colour goes on the settings button?": true, "Which size?": false} {
		in, _ := json.Marshal(map[string]any{"questions": []any{map[string]any{"question": q, "header": "Colour"}}})
		if got := c.Shows(ask, answer.Parse(ask), harness.Call{Tool: "AskUserQuestion", Input: in}); got != want {
			t.Errorf("ask %q: %v", q, got)
		}
	}
}
