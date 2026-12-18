package transcript

// Claude Code's subagents, as observed in 2.1.351 on 2026-12-18 (keys and
// nesting only). Beside a session's <id>.jsonl is <id>/subagents/ with, for
// each agent the session started, however deep:
//
//   - agent-<agentId>.meta.json: {agentType, description, toolUseId (the
//     Agent call in whoever started it), parentAgentId (an agent started by
//     another), spawnDepth, finished (true once it ended)}. A workflow's
//     agents are in workflows/<runId>/ instead, their description is the
//     label, and they have workflowPhase but neither toolUseId nor finished.
//   - agent-<agentId>.jsonl: its own transcript, records as in record.go with
//     isSidechain:true. The first user record is its task. In a workflow's it
//     is framed, "[Workflow harness — computed task] … follows:" over indented
//     lines, after one that repeats the person's own request; in a fork it
//     comes after </fork-boilerplate> and "Your directive:". The files can
//     be very large (100 MB was seen).
//
// A subagent's call waiting for an OK is in its file before the prompt shows.
// The main agent's often isn't: a message that says something and then asks is
// written whole only once it's answered, so neither the call nor the words
// before it can be read while it waits; the PermissionRequest hook has the
// call. A
// workflow's run is tied to the call that started it by the parent's result
// for that call: toolUseResult {runId, workflowName, …}.

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tsoporan/pocketewe/internal/answer"
	"github.com/tsoporan/pocketewe/internal/harness"
)

// Claude is Claude Code's harness.Adapter, over a NewReader.
type Claude struct {
	r     *Reader
	mu    sync.Mutex
	teams map[string]map[string]*member // session → agent id → agent
}

// NewClaude returns the adapter that reads main sessions through r.
func NewClaude(r *Reader) *Claude {
	return &Claude{r: r, teams: map[string]map[string]*member{}}
}

// member is one subagent's files.
type member struct {
	metaPath string
	metaMod  time.Time
	meta     agentMeta
	run      string // the workflow run it belongs to
	started  time.Time
	task     string
	file     *file // its transcript; nil until first read
}

type agentMeta struct {
	Type        string `json:"agentType"`
	Description string `json:"description"`
	ToolUseID   string `json:"toolUseId"`
	Parent      string `json:"parentAgentId"`
	Phase       string `json:"workflowPhase"`
	Finished    bool   `json:"finished"`
}

// The parts of a subagent's transcript that are read: its first records for
// the task, then from sideTail before the end on. The call it waits on is
// among its last records.
const (
	sideHeadLines = 8
	sideTail      = 1 << 20
)

// Session implements harness.Adapter.
func (c *Claude) Session(id string) (*harness.Session, error) {
	if _, err := c.r.Read(id); err != nil {
		return nil, err
	}
	c.r.mu.Lock()
	f := c.r.files[id]
	if f == nil {
		c.r.mu.Unlock()
		return nil, ErrNotFound
	}
	main := harness.Agent{State: harness.Working, Prompt: f.st.prompt, PromptAt: f.st.turnStart, Said: f.st.lastMsg, Open: f.st.calls(), Closed: slices.Clone(f.st.closed)}
	if f.st.ended() {
		main.State = harness.Done
	}
	started := map[string]asked{} // the call that started an agent or a run → your prompt then
	for call, p := range f.st.spawns {
		started[call] = p
	}
	runs := map[string]workflowRun{}
	for run, w := range f.st.runs {
		runs[run] = w
	}
	dir := strings.TrimSuffix(f.path, ".jsonl")
	c.r.mu.Unlock()

	c.mu.Lock()
	defer c.mu.Unlock()
	team := c.refresh(id, filepath.Join(dir, "subagents"))
	out := &harness.Session{Agents: []harness.Agent{main}}
	ids := make([]string, 0, len(team))
	for id := range team {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(a, b string) int {
		return cmp.Or(team[a].started.Compare(team[b].started), strings.Compare(a, b))
	})
	seen := map[string]bool{}
	for _, aid := range ids {
		m := team[aid]
		a := harness.Agent{
			ID: aid, Parent: m.meta.Parent, Type: m.meta.Type, Name: oneLine(m.meta.Description), Task: m.task,
			Group: m.run, Phase: m.meta.Phase, State: harness.Working,
		}
		if m.meta.Finished || m.file != nil && m.file.st.ended() {
			a.State = harness.Done
		} else if m.file != nil {
			a.Said, a.Open, a.Closed = m.file.st.lastMsg, m.file.st.calls(), slices.Clone(m.file.st.closed)
		}
		// Your prompt: that of the agent it goes back to, which the main
		// agent started.
		top := m
		for range len(team) {
			up := team[top.meta.Parent]
			if up == nil {
				break
			}
			top = up
		}
		call := top.meta.ToolUseID
		if top.run != "" {
			call = runs[top.run].call
		}
		if p, ok := started[call]; ok {
			a.Prompt, a.PromptAt = p.prompt, p.at
		}
		if m.run != "" && !seen[m.run] {
			seen[m.run] = true
			out.Groups = append(out.Groups, harness.Group{ID: m.run, Name: runs[m.run].name})
		}
		out.Agents = append(out.Agents, a)
	}
	return out, nil
}

// refresh lists the session's subagents and reads what changed in the files of
// those still going. A file that can't be read leaves its agent without calls.
// Callers hold c.mu.
func (c *Claude) refresh(session, dir string) map[string]*member {
	team := c.teams[session]
	if team == nil {
		team = map[string]*member{}
		c.teams[session] = team
	}
	live := map[string]bool{}
	add := func(dir, run string) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range entries {
			id, isMeta := strings.CutSuffix(e.Name(), ".meta.json")
			id, isAgent := strings.CutPrefix(id, "agent-")
			if !isMeta || !isAgent {
				continue
			}
			live[id] = true
			m := team[id]
			if m == nil {
				m = &member{metaPath: filepath.Join(dir, e.Name()), run: run}
				team[id] = m
			}
			m.refresh()
		}
	}
	add(dir, "")
	runs, _ := os.ReadDir(filepath.Join(dir, "workflows"))
	for _, e := range runs {
		if e.IsDir() {
			add(filepath.Join(dir, "workflows", e.Name()), e.Name())
		}
	}
	for id := range team {
		if !live[id] {
			delete(team, id)
		}
	}
	return team
}

func (m *member) refresh() {
	if fi, err := os.Stat(m.metaPath); err == nil && !fi.ModTime().Equal(m.metaMod) {
		b, err := os.ReadFile(m.metaPath)
		var meta agentMeta
		if err == nil && json.Unmarshal(b, &meta) == nil { // else half written: next time
			m.meta, m.metaMod = meta, fi.ModTime()
		}
	}
	if m.meta.Finished {
		m.file = nil // only its name and state are shown
		return
	}
	p := strings.TrimSuffix(m.metaPath, ".meta.json") + ".jsonl"
	fi, err := os.Stat(p)
	if err != nil {
		return
	}
	if m.file == nil || fi.Size() < m.file.off {
		f := &file{path: p, decode: one(decodeSide), st: newState()}
		m.started, m.task = f.head()
		if from := fi.Size() - sideTail; from > 0 {
			if f.off, err = lineAfter(p, from); err != nil {
				return
			}
		}
		m.file = f
	} else if fi.Size() == m.file.size && fi.ModTime().Equal(m.file.mod) {
		return
	}
	if m.file.tail() == nil {
		m.file.size, m.file.mod = fi.Size(), fi.ModTime()
	}
}

// head reads when a subagent started and what it was asked to do.
func (f *file) head() (started time.Time, task string) {
	fh, err := os.Open(f.path)
	if err != nil {
		return
	}
	defer fh.Close()
	br := bufio.NewReaderSize(fh, 64<<10)
	for range sideHeadLines {
		line, _, err := readLine(br)
		if err != nil {
			return
		}
		for _, r := range f.decode(line) {
			if started.IsZero() {
				started = r.at
			}
			if r.Type != "user" {
				continue
			}
			text := r.prompt
			for _, b := range r.blocks {
				if b.Type == "text" && hasToolResult(r.blocks) { // a fork's
					text += "\n" + b.Text
				}
			}
			if t := sideTask(text); t != "" {
				return started, t
			}
		}
	}
	return
}

// maxTask bounds a subagent's task and a person's prompt, in characters.
const maxTask = 400

// sideTask is the task in a subagent's first prompt, out of its frame.
func sideTask(text string) string {
	if strings.HasPrefix(text, "[Workflow harness") {
		_, rest, ok := strings.Cut(text, "computed task]")
		if !ok {
			return "" // the person's own request, repeated
		}
		if _, body, ok := strings.Cut(rest, "follows:\n"); ok {
			rest = body
		}
		text = rest
	}
	if _, rest, ok := strings.Cut(text, "</fork-boilerplate>"); ok {
		text = strings.TrimPrefix(strings.TrimSpace(rest), "Your directive:")
	}
	return clip(oneLine(imagePaths(text)), maxTask)
}

// lineAfter is the offset of the first line that starts at or after off.
func lineAfter(path string, off int64) (int64, error) {
	fh, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer fh.Close()
	if _, err := fh.Seek(off-1, io.SeekStart); err != nil {
		return 0, err
	}
	br := bufio.NewReaderSize(fh, 64<<10)
	n := off - 1
	for {
		chunk, err := br.ReadSlice('\n')
		n += int64(len(chunk))
		switch {
		case err == nil:
			return n, nil
		case errors.Is(err, io.EOF):
			return n - int64(len(chunk)), nil // mid-line at the end: wait for it
		case !errors.Is(err, bufio.ErrBufferFull):
			return 0, err
		}
	}
}

// Shows implements harness.Adapter.
func (c *Claude) Shows(screen string, s answer.Screen, call harness.Call) bool {
	var in struct {
		Command   string `json:"command"`
		FilePath  string `json:"file_path"`
		Notebook  string `json:"notebook_path"`
		Path      string `json:"path"`
		URL       string `json:"url"`
		Questions []struct {
			Question string `json:"question"`
			Header   string `json:"header"`
		} `json:"questions"`
	}
	_ = json.Unmarshal(call.Input, &in)
	dialog := strings.Join(s.Dialog, "\n")
	switch call.Tool {
	case "Bash":
		// A command taller than the screen isn't read: then the tool is all
		// there is to go by.
		return s.Tool == "Bash command" && (s.Command == "" || answer.SameCommand(s.Command, in.Command))
	case "AskUserQuestion":
		if s.Tool != "" {
			return false
		}
		for _, q := range in.Questions {
			if q.Question != "" && answer.HasText(screen, q.Question) {
				return true
			}
			if s.Review != nil && slices.ContainsFunc(s.Review, func(r answer.ReviewItem) bool { return r.Question == q.Header }) {
				return true
			}
		}
		return false
	case "Workflow":
		return strings.Contains(dialog, "Run a dynamic workflow?")
	case "Agent", "Task":
		return false // running: it asks for nothing itself
	}
	if s.Tool == "" || s.Tool == "Bash command" {
		return false
	}
	if p := cmp.Or(in.FilePath, in.Notebook); s.Target != "" {
		return p != "" && path.Base(p) == path.Base(s.Target)
	} else if p = cmp.Or(p, in.URL, in.Path); p != "" {
		return answer.HasText(dialog, p)
	}
	name := call.Tool // an MCP tool's is mcp__<server>__<tool>
	if i := strings.LastIndex(name, "__"); i >= 0 {
		name = name[i+2:]
	}
	return strings.Contains(dialog, name)
}

// callKinds are Claude Code's tools in the protocol's words.
var callKinds = map[string]harness.Kind{
	"Bash": harness.Execute, "Read": harness.Read, "Grep": harness.Search, "Glob": harness.Search,
	"Edit": harness.Edit, "MultiEdit": harness.Edit, "Write": harness.Edit, "NotebookEdit": harness.Edit,
	"WebFetch": harness.Fetch, "WebSearch": harness.Fetch, "AskUserQuestion": harness.Question,
}

// CallKind is a Claude Code tool's kind.
func CallKind(tool string) harness.Kind { return cmp.Or(callKinds[tool], harness.Other) }

// callAbout is a call's own description, which Bash and Agent have.
func callAbout(input json.RawMessage) string {
	var in struct {
		Description string `json:"description"`
	}
	_ = json.Unmarshal(input, &in)
	return in.Description
}

// callSubject is what a call is about: the command, the file, the address or
// the question.
func callSubject(input json.RawMessage) string {
	var in struct {
		Command   string `json:"command"`
		FilePath  string `json:"file_path"`
		Notebook  string `json:"notebook_path"`
		URL       string `json:"url"`
		Query     string `json:"query"`
		Questions []struct {
			Question string `json:"question"`
		} `json:"questions"`
	}
	_ = json.Unmarshal(input, &in)
	if len(in.Questions) > 0 {
		return in.Questions[0].Question
	}
	return cmp.Or(in.Command, in.FilePath, in.Notebook, in.URL, in.Query)
}

// calls are the calls with no result yet, oldest first.
func (s *state) calls() []harness.Call {
	var open []*call
	ids := map[*call]string{}
	for id, c := range s.open {
		open = append(open, c)
		ids[c] = id
	}
	slices.SortFunc(open, func(a, b *call) int { return a.seq - b.seq })
	var out []harness.Call
	for _, c := range open {
		out = append(out, harness.Call{
			ID: ids[c], Tool: c.name, Kind: CallKind(c.name), Input: c.input,
			Cwd: c.cwd, Why: c.why, About: callAbout(c.input), At: c.step.At,
		})
	}
	return out
}

// ended reports whether the agent finished its turn.
func (s *state) ended() bool { return s.stop == "end_turn" && len(s.open) == 0 }

// ClaudeAsk reads the input of Claude Code's PermissionRequest hook, which
// runs as it is about to ask for an OK, for a question too: {hook_event_name,
// session_id, cwd, tool_name, tool_input, and in a subagent agent_id and
// agent_type}. It has no tool_use_id.
func ClaudeAsk(input []byte) (harness.Ask, bool) {
	var in struct {
		Event     string          `json:"hook_event_name"`
		Session   string          `json:"session_id"`
		AgentID   string          `json:"agent_id"`
		AgentType string          `json:"agent_type"`
		Tool      string          `json:"tool_name"`
		Input     json.RawMessage `json:"tool_input"`
		Cwd       string          `json:"cwd"`
	}
	if json.Unmarshal(input, &in) != nil || in.Event != "PermissionRequest" || in.Session == "" || in.Tool == "" {
		return harness.Ask{}, false
	}
	return harness.Ask{
		Session: in.Session, Agent: in.AgentID, Type: in.AgentType, Tool: in.Tool, Kind: CallKind(in.Tool),
		About: callAbout(in.Input), Subject: callSubject(in.Input), Input: in.Input, Cwd: in.Cwd,
	}, true
}
