package transcript

// Codex CLI sessions, as observed in its 0.172 release (keys and nesting
// only, November 2026). Under Codex's home (~/.codex):
//
//   - sessions/YYYY/MM/DD/rollout-<timestamp>-<id>.jsonl: one JSON object per
//     line, {timestamp, type, ordinal, payload}, appended as the thread runs.
//     The first line is type session_meta, payload {id, cwd, thread_source,
//     source, originator, cli_version, …}. thread_source is "user" for a
//     thread someone started, "guardian_review" for an approval review and
//     "subagent" for a spawned agent; those two get their own rollouts.
//   - type event_msg, payload.type item_completed, payload.item: what the
//     terminal shows, each written once it is done. Item types read here:
//     UserMessage {content: [{type:"text", text}]}, a typed prompt or, when
//     its text starts with <send_user_message_question_reply>, the answer
//     to a question; AgentMessage {phase: "commentary" | "final_answer",
//     content: [{type:"Text", text}], and for a question delivery:"async"
//     and questions: [{title, options: [string]}]}; CommandExecution
//     {command: argv, status, exit_code}; FileChange {changes: {path: {type:
//     "add" | "update" | "delete"}}, status}. Others (Reasoning, Extension,
//     SubAgentActivity, McpToolCall, …) are skipped.
//   - A question (the request_user_input_async tool) doesn't stop the turn:
//     the terminal queues it under the work until it's answered, and the
//     answer arrives as a UserMessage.
//   - The response_item lines repeat the model's side of the same turn with
//     injected context (AGENTS.md, the environment) as user messages; they
//     aren't read.
//   - session_index.jsonl: {id, thread_name, updated_at} per line, appended
//     whenever a thread is named or renamed; the last line for an id counts.
//
// herdr's codex integration reports no session: Codex runs its threads in a
// background app-server, so the SessionStart hook runs without the pane's
// herdr environment. Find joins a pane to its thread by the terminal title
// Codex sets, "<thread name> | <dir>".

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// codexLine is one rollout line.
type codexLine struct {
	Timestamp string `json:"timestamp"`
	Type      string `json:"type"`
	Payload   struct {
		Type         string    `json:"type"`
		Cwd          string    `json:"cwd"`
		ThreadSource string    `json:"thread_source"`
		Item         codexItem `json:"item"`
	} `json:"payload"`
}

type codexItem struct {
	Type    string `json:"type"`
	ID      string `json:"id"`
	Phase   string `json:"phase"`
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	Questions []struct {
		Title   string            `json:"title"`
		Options []json.RawMessage `json:"options"`
	} `json:"questions"`
	Command  json.RawMessage `json:"command"`
	Status   string          `json:"status"`
	ExitCode *int            `json:"exit_code"`
	Changes  map[string]struct {
		Type string `json:"type"`
	} `json:"changes"`
}

const codexReplyTag = "<send_user_message_question_reply>"

// codexDecoder keeps the thread's cwd and the id of the question waiting
// for its answer.
type codexDecoder struct {
	cwd string
	ask string
}

func newCodexDecoder() lineDecoder {
	d := &codexDecoder{}
	return d.line
}

func (d *codexDecoder) line(b []byte) []record {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || b[0] != '{' {
		return nil
	}
	var l codexLine
	if json.Unmarshal(b, &l) != nil {
		return nil
	}
	if l.Type == "session_meta" {
		d.cwd = l.Payload.Cwd
		return nil
	}
	if l.Type != "event_msg" || l.Payload.Type != "item_completed" {
		return nil
	}
	at, _ := time.Parse(time.RFC3339Nano, l.Timestamp)
	it := l.Payload.Item
	switch it.Type {
	case "UserMessage":
		text := it.text("text")
		if strings.HasPrefix(strings.TrimSpace(text), codexReplyTag) {
			if d.ask == "" {
				return nil
			}
			id := d.ask
			d.ask = ""
			content, _ := json.Marshal(codexReply(text))
			return []record{{Type: "user", Cwd: d.cwd, at: at, blocks: []block{{Type: "tool_result", ToolUseID: id, Content: content}}}}
		}
		if strings.TrimSpace(text) == "" {
			return nil
		}
		d.ask = "" // a new prompt leaves the question unanswered (startTurn)
		return []record{{Type: "user", Source: "typed", Cwd: d.cwd, at: at, prompt: text}}
	case "AgentMessage":
		if len(it.Questions) > 0 {
			if it.ID == "" {
				return nil
			}
			d.ask = it.ID
			input, _ := json.Marshal(map[string]any{"questions": codexQuestions(it)})
			return []record{{Type: "assistant", Cwd: d.cwd, at: at, blocks: []block{{Type: "tool_use", ID: it.ID, Name: "AskUserQuestion", Input: input}}}}
		}
		t := strings.TrimSpace(it.text("Text"))
		if t == "" {
			return nil
		}
		return []record{{Type: "assistant", Cwd: d.cwd, at: at, blocks: []block{{Type: "text", Text: t}}}}
	case "CommandExecution":
		cmd := codexCommand(it.Command)
		if cmd == "" || it.ID == "" {
			return nil
		}
		input, _ := json.Marshal(map[string]string{"command": cmd})
		failed := it.Status == "failed" || (it.ExitCode != nil && *it.ExitCode != 0)
		return d.done(at, it.ID, "Bash", input, failed)
	case "FileChange":
		paths := make([]string, 0, len(it.Changes))
		for p := range it.Changes {
			paths = append(paths, p)
		}
		slices.Sort(paths)
		var out []record
		for i, p := range paths {
			name := "Edit"
			if it.Changes[p].Type == "add" {
				name = "Write"
			}
			input, _ := json.Marshal(map[string]string{"file_path": p})
			out = append(out, d.done(at, fmt.Sprintf("%s#%d", it.ID, i), name, input, it.Status == "failed")...)
		}
		return out
	}
	return nil
}

// done is a finished tool call: the call and its result.
func (d *codexDecoder) done(at time.Time, id, name string, input json.RawMessage, failed bool) []record {
	return []record{
		{Type: "assistant", Cwd: d.cwd, at: at, blocks: []block{{Type: "tool_use", ID: id, Name: name, Input: input}}},
		{Type: "user", Cwd: d.cwd, at: at, blocks: []block{{Type: "tool_result", ToolUseID: id, Content: json.RawMessage(`""`), IsError: failed}}},
	}
}

// text joins the item's content blocks of the given type.
func (it codexItem) text(typ string) string {
	var parts []string
	for _, c := range it.Content {
		if c.Type == typ {
			parts = append(parts, c.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// codexQuestions is a question item as AskUserQuestion's questions. An
// option is a string, or an object with a label.
func codexQuestions(it codexItem) []map[string]any {
	var qs []map[string]any
	for _, q := range it.Questions {
		var opts []map[string]string
		for _, raw := range q.Options {
			var label string
			if json.Unmarshal(raw, &label) != nil {
				var o struct {
					Label       string `json:"label"`
					Description string `json:"description"`
				}
				if json.Unmarshal(raw, &o) != nil {
					continue
				}
				label = o.Label
			}
			if label = strings.TrimSpace(label); label != "" {
				opts = append(opts, map[string]string{"label": label})
			}
		}
		qs = append(qs, map[string]any{"question": strings.TrimSpace(q.Title), "options": opts})
	}
	return qs
}

// codexReply is the answers in a question reply, one per line, or the
// reply as written when they don't decode.
func codexReply(text string) string {
	body := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text), codexReplyTag))
	body = strings.TrimSpace(strings.TrimSuffix(body, "</send_user_message_question_reply>"))
	var answers []struct {
		Answer string `json:"answer"`
	}
	if json.Unmarshal([]byte(body), &answers) != nil {
		return body
	}
	var out []string
	for _, a := range answers {
		out = append(out, a.Answer)
	}
	return strings.Join(out, "\n")
}

// codexCommand is the command line of an argv: the script of a shell's -c
// or -lc, else the words joined.
func codexCommand(raw json.RawMessage) string {
	var argv []string
	if json.Unmarshal(raw, &argv) != nil {
		var s string
		if json.Unmarshal(raw, &s) != nil {
			return ""
		}
		return s
	}
	if n := len(argv); n == 3 && (argv[1] == "-c" || argv[1] == "-lc") {
		return argv[2]
	}
	return strings.Join(argv, " ")
}

// codexIndex caches session_index.jsonl: the latest name of each thread.
type codexIndex struct {
	mu    sync.Mutex
	path  string
	size  int64
	mod   time.Time
	names map[string]string // id → thread name
}

func (x *codexIndex) load() map[string]string {
	x.mu.Lock()
	defer x.mu.Unlock()
	fi, err := os.Stat(x.path)
	if err != nil {
		return nil
	}
	if x.names != nil && fi.Size() == x.size && fi.ModTime().Equal(x.mod) {
		return x.names
	}
	fh, err := os.Open(x.path)
	if err != nil {
		return nil
	}
	defer fh.Close()
	names := map[string]string{}
	sc := bufio.NewScanner(fh)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		var e struct {
			ID         string `json:"id"`
			ThreadName string `json:"thread_name"`
		}
		if json.Unmarshal(sc.Bytes(), &e) == nil && e.ID != "" {
			names[e.ID] = oneLine(e.ThreadName)
		}
	}
	x.names, x.size, x.mod = names, fi.Size(), fi.ModTime()
	return names
}

// NewCodexReader reads Codex sessions under its home dir (~/.codex).
func NewCodexReader(home string) *Reader {
	idx := &codexIndex{path: filepath.Join(home, "session_index.jsonl")}
	find := func(id string) (string, os.FileInfo, error) { return findCodex(home, id) }
	return &Reader{
		files:   map[string]*file{},
		find:    find,
		decoder: newCodexDecoder,
		title:   func(id string) string { return idx.load()[id] },
		findPane: func(cwd, title string) string {
			// "<thread name> | <dir>", and while it waits on the person
			// "[ . ] Action Required | <thread name> | <dir>": try the name
			// with leading segments dropped, longest first.
			parts := strings.Split(title, " | ")
			if len(parts) < 2 || cwd == "" {
				return ""
			}
			names := idx.load()
			for k := 0; k < len(parts)-1; k++ {
				name := strings.TrimSpace(strings.Join(parts[k:len(parts)-1], " | "))
				if name == "" {
					continue
				}
				match, n := "", 0
				for id, tn := range names {
					if tn != name || !sessionRe.MatchString(id) {
						continue
					}
					p, _, err := find(id)
					if err != nil {
						continue
					}
					src, dir := codexMeta(p)
					if src != "user" || filepath.Clean(dir) != filepath.Clean(cwd) {
						continue
					}
					match, n = id, n+1
				}
				switch n {
				case 1:
					return match
				case 0:
					continue
				default:
					return "" // two threads fit: don't guess
				}
			}
			return ""
		},
	}
}

// DefaultCodexHome is $CODEX_HOME, else ~/.codex, or "" without a home dir.
func DefaultCodexHome() string {
	if h := os.Getenv("CODEX_HOME"); h != "" {
		return h
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".codex")
}

// findCodex looks for sessions/*/*/*/rollout-*-<id>.jsonl.
func findCodex(home, id string) (string, os.FileInfo, error) {
	matches, _ := filepath.Glob(filepath.Join(home, "sessions", "*", "*", "*", "rollout-*-"+id+".jsonl"))
	for _, p := range matches {
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() {
			return p, info, nil
		}
	}
	return "", nil, ErrNotFound
}

// codexMeta reads a rollout's thread_source and cwd from its first line.
func codexMeta(path string) (source, cwd string) {
	fh, err := os.Open(path)
	if err != nil {
		return "", ""
	}
	defer fh.Close()
	line, _, err := readLine(bufio.NewReaderSize(fh, 64<<10))
	if line == nil && err != nil {
		return "", ""
	}
	var l codexLine
	if json.Unmarshal(line, &l) != nil || l.Type != "session_meta" {
		return "", ""
	}
	return l.Payload.ThreadSource, l.Payload.Cwd
}

// Find returns the id of the session a pane runs, from its cwd and terminal
// title, for a kind herdr reports no session for; "" when the reader can't
// tell or there is more than one.
func (r *Reader) Find(cwd, title string) string {
	if r.findPane == nil {
		return ""
	}
	return r.findPane(cwd, title)
}
