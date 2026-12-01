package transcript

// Antigravity CLI (agy) sessions, as observed in its 1.5 releases (keys and
// nesting only, November 2026). herdr's antigravity-cli integration reports
// the conversation id as the agent's session (source herdr:antigravity_cli).
// Under agy's home (~/.gemini/antigravity-cli):
//
//   - brain/<id>/.system_generated/logs/transcript.jsonl: one JSON object per
//     step, appended about a second after it ends, never rewritten. Every
//     line has step_index, type, source, status and created_at (RFC 3339,
//     UTC). Types: USER_INPUT (source USER_EXPLICIT; content is the prompt),
//     PLANNER_RESPONSE (the model: content, its text, and tool_calls [{name,
//     args}], where each arg value is itself a JSON-encoded string),
//     GENERIC (one per tool call, in order: its result, status DONE, ERROR,
//     or RUNNING for one that went on in the background), SYSTEM_MESSAGE,
//     CHECKPOINT and ERROR_MESSAGE.
//   - A tool call waiting for approval has no GENERIC line yet: its
//     PLANNER_RESPONSE is written before the approval prompt shows.
//   - A typed prompt (agy 1.5.20) is wrapped: "<USER_REQUEST>\n…\n
//     </USER_REQUEST>" and an <ADDITIONAL_METADATA> block (the local time).
//   - ask_question {questions: a JSON-encoded list of {question, options:
//     [string], is_multi_select}} is its question to the person; it is read
//     as Claude Code's AskUserQuestion.
//   - annotations/<id>.pbtxt: protobuf text, `title:"…"`, written about a
//     second after the first prompt.
//
// Lines are turned into the Claude Code record shapes the state reads, with
// agy's tools named as Claude Code's (run_command is Bash, read_file Read,
// edit_file Edit, write_file Write), so Steps, Now, the last message and
// the pending command read the same way.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// agyLine is one transcript.jsonl line.
type agyLine struct {
	StepIndex int    `json:"step_index"`
	Type      string `json:"type"`
	Source    string `json:"source"`
	Status    string `json:"status"`
	CreatedAt string `json:"created_at"`
	Content   string `json:"content"`
	ToolCalls []struct {
		Name string                     `json:"name"`
		Args map[string]json.RawMessage `json:"args"`
	} `json:"tool_calls"`
}

// agyTools maps agy's tool names to Claude Code's, and its argument names to
// the input keys phrase and pendingOf read.
var agyTools = map[string]struct {
	name string
	args map[string]string
}{
	"run_command": {"Bash", map[string]string{"CommandLine": "command", "toolSummary": "description"}},
	"read_file":   {"Read", map[string]string{"Path": "file_path"}},
	"edit_file":   {"Edit", map[string]string{"Path": "file_path"}},
	"write_file":  {"Write", map[string]string{"Path": "file_path"}},
}

// agyDecoder turns agy's lines into records. It keeps the ids of the tool
// calls still waiting for their GENERIC line, oldest first.
type agyDecoder struct {
	open []string
}

func newAgyDecoder() lineDecoder {
	d := &agyDecoder{}
	return one(d.line)
}

func (d *agyDecoder) line(b []byte) (record, bool) {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || b[0] != '{' {
		return record{}, false
	}
	var l agyLine
	if json.Unmarshal(b, &l) != nil {
		return record{}, false
	}
	at, _ := time.Parse(time.RFC3339Nano, l.CreatedAt)
	switch l.Type {
	case "USER_INPUT":
		if l.Source != "USER_EXPLICIT" || strings.TrimSpace(l.Content) == "" {
			return record{}, false
		}
		d.open = nil // the new turn's start closes the old calls (startTurn)
		return record{Type: "user", Source: "typed", at: at, prompt: agyPrompt(l.Content)}, true
	case "PLANNER_RESPONSE":
		r := record{Type: "assistant", at: at}
		if t := strings.TrimSpace(l.Content); t != "" {
			r.blocks = append(r.blocks, block{Type: "text", Text: t})
		}
		for i, c := range l.ToolCalls {
			id := fmt.Sprintf("agy-%d-%d", l.StepIndex, i)
			name, input := agyInput(c.Name, c.Args)
			r.blocks = append(r.blocks, block{Type: "tool_use", ID: id, Name: name, Input: input})
			d.open = append(d.open, id)
		}
		return r, len(r.blocks) > 0
	case "GENERIC":
		if len(d.open) == 0 {
			return record{}, false
		}
		id := d.open[0]
		d.open = d.open[1:]
		content, _ := json.Marshal(l.Content)
		return record{Type: "user", at: at, blocks: []block{{Type: "tool_result", ToolUseID: id, Content: content, IsError: l.Status == "ERROR"}}}, true
	}
	return record{}, false
}

// agyPrompt is a typed prompt without agy's <USER_REQUEST> wrapper and the
// metadata after it.
func agyPrompt(content string) string {
	const open, end = "<USER_REQUEST>", "</USER_REQUEST>"
	i := strings.Index(content, open)
	if i < 0 {
		return content
	}
	rest := content[i+len(open):]
	if j := strings.Index(rest, end); j >= 0 {
		rest = rest[:j]
	}
	return strings.TrimSpace(rest)
}

// agyQuestions is ask_question's questions arg as AskUserQuestion's input.
func agyQuestions(raw json.RawMessage) (json.RawMessage, bool) {
	var enc string
	if json.Unmarshal(raw, &enc) != nil {
		return nil, false
	}
	var list string // the arg is a JSON string holding the JSON list
	if json.Unmarshal([]byte(enc), &list) != nil {
		list = enc
	}
	var qs []struct {
		Question    string   `json:"question"`
		Options     []string `json:"options"`
		MultiSelect bool     `json:"is_multi_select"`
	}
	if json.Unmarshal([]byte(list), &qs) != nil || len(qs) == 0 {
		return nil, false
	}
	type option struct {
		Label string `json:"label"`
	}
	type question struct {
		Question    string   `json:"question"`
		MultiSelect bool     `json:"multiSelect"`
		Options     []option `json:"options"`
	}
	out := struct {
		Questions []question `json:"questions"`
	}{}
	for _, q := range qs {
		qq := question{Question: q.Question, MultiSelect: q.MultiSelect}
		for _, o := range q.Options {
			qq.Options = append(qq.Options, option{Label: o})
		}
		out.Questions = append(out.Questions, qq)
	}
	b, err := json.Marshal(out)
	return b, err == nil
}

// agyInput is a tool call as Claude Code's name and input. The args read
// here are strings holding JSON-encoded strings; other tools' args can be
// arrays or objects, which are left out. A value that won't decode is kept
// as written.
func agyInput(name string, args map[string]json.RawMessage) (string, json.RawMessage) {
	if name == "ask_question" {
		if in, ok := agyQuestions(args["questions"]); ok {
			return "AskUserQuestion", in
		}
	}
	in := map[string]string{}
	t, known := agyTools[name]
	for k, raw := range args {
		var v string
		if json.Unmarshal(raw, &v) != nil {
			continue // not a string: not an arg read here
		}
		var s string
		if json.Unmarshal([]byte(v), &s) != nil {
			s = v
		}
		if known {
			if key, ok := t.args[k]; ok {
				in[key] = s
			}
		}
	}
	if known {
		name = t.name
	}
	b, _ := json.Marshal(in)
	return name, b
}

// NewAgyReader reads agy sessions under its home dir (~/.gemini/antigravity-cli).
func NewAgyReader(home string) *Reader {
	return &Reader{
		files: map[string]*file{},
		find: func(id string) (string, os.FileInfo, error) {
			p := filepath.Join(home, "brain", id, ".system_generated", "logs", "transcript.jsonl")
			info, err := os.Stat(p)
			if err != nil || !info.Mode().IsRegular() {
				return "", nil, ErrNotFound
			}
			return p, info, nil
		},
		decoder: newAgyDecoder,
		title: func(id string) string {
			b, err := os.ReadFile(filepath.Join(home, "annotations", id+".pbtxt"))
			if err != nil {
				return ""
			}
			return agyTitle(string(b))
		},
	}
}

// DefaultAgyHome is ~/.gemini/antigravity-cli, or "" without a home dir.
func DefaultAgyHome() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".gemini", "antigravity-cli")
}

// agyTitle reads `title:"…"` from an annotation, or "".
func agyTitle(pbtxt string) string {
	for _, l := range strings.Split(pbtxt, "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(l), "title:"); ok {
			if s, err := strconv.Unquote(strings.TrimSpace(v)); err == nil {
				return oneLine(s)
			}
		}
	}
	return ""
}
