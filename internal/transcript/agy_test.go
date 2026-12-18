package transcript

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

const agySession = "0a6e9f2c-1d5b-4c8e-9a71-3f2b8c4d5e60"

// agyHome copies the fixture agy home into a temp dir, so a test can append.
func agyHome(t *testing.T) string {
	t.Helper()
	src := filepath.Join("..", "fakeherdr", "testdata", "agy")
	dst := t.TempDir()
	err := filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		out := filepath.Join(dst, rel)
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return err
		}
		return os.WriteFile(out, b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

func TestAgyPendingCommand(t *testing.T) {
	r := NewAgyReader(agyHome(t))
	snap, err := r.Read(agySession)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Title != "Clear the stale build folder" {
		t.Errorf("title %q", snap.Title)
	}
	p := snap.Pending
	if p == nil || p.Tool != "Bash" || p.Command != "rm -rf dist && bun run build" || p.Description != "Clear dist and rebuild" {
		t.Fatalf("pending %+v", p)
	}
	if p.LedHere != "The build writes to dist, so I'll clear it and run the build." {
		t.Errorf("led here %q", p.LedHere)
	}
	var kinds []StepKind
	for _, s := range snap.Steps {
		kinds = append(kinds, s.Kind)
	}
	if len(kinds) != 3 || kinds[0] != KindYou || kinds[1] != KindOK || kinds[2] != KindNow {
		t.Errorf("steps %+v", snap.Steps)
	}
}

func TestAgyFinishedTurnAsks(t *testing.T) {
	home := agyHome(t)
	path := filepath.Join(home, "brain", agySession, ".system_generated", "logs", "transcript.jsonl")
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(`{"step_index":5,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-11-20T15:01:00Z","content":"built in 2.1s"}` + "\n" +
		`{"step_index":6,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-20T15:01:03Z","content":"The build passes again.\n\nWant me to commit it, or leave it unstaged?"}` + "\n")
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	snap, err := NewAgyReader(home).Read(agySession)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Pending != nil {
		t.Errorf("pending %+v after its result", snap.Pending)
	}
	if !snap.LastAsks || len(snap.LastOptions) != 2 || snap.LastOptions[0] != "Commit it" {
		t.Errorf("asks %v options %q", snap.LastAsks, snap.LastOptions)
	}
}

func TestAgyTitle(t *testing.T) {
	for in, want := range map[string]string{
		`title:"Plain"`:            "Plain",
		"title:\"Line\\none\"\n":   "Line one",
		`title:"Quote \"inside\""`: `Quote "inside"`,
		`other:"x"`:                "",
	} {
		if got := agyTitle(in); got != want {
			t.Errorf("agyTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

// A tool call whose args aren't all strings (agy's update_steps takes an
// array) still counts, so the GENERIC lines after it answer the right calls.
func TestAgyNonStringArgs(t *testing.T) {
	d := newAgyDecoder()
	lines := []string{
		`{"step_index":1,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-11-20T15:00:00Z","content":"Plan it, then run the tests."}`,
		`{"step_index":2,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-20T15:00:01Z","tool_calls":[{"name":"update_steps","args":{"steps":[{"title":"one"}]}},{"name":"run_command","args":{"CommandLine":"\"go test ./...\""}}]}`,
		`{"step_index":3,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-11-20T15:00:02Z","content":"steps saved"}`,
	}
	st := newState()
	for _, l := range lines {
		rs := d([]byte(l))
		if len(rs) != 1 {
			t.Fatalf("line dropped: %s", l)
		}
		st.apply(rs[0])
	}
	p := st.snapshot().Pending
	if p == nil || p.Tool != "Bash" || p.Command != "go test ./..." {
		t.Errorf("pending %+v, want the run_command still open", p)
	}
}

// The turn's commands, with the ones that still wait: not those of the last.
func TestAgyCommands(t *testing.T) {
	d, st := newAgyDecoder(), newState()
	for _, l := range []string{
		`{"step_index":1,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-11-20T15:00:00Z","content":"List it."}`,
		`{"step_index":2,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-20T15:00:01Z","tool_calls":[{"name":"run_command","args":{"CommandLine":"\"ls\""}}]}`,
		`{"step_index":3,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-11-20T15:00:02Z","content":"dist"}`,
		`{"step_index":4,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-11-20T15:01:00Z","content":"Now build."}`,
		`{"step_index":5,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-20T15:01:01Z","tool_calls":[{"name":"run_command","args":{"CommandLine":"\"make clean\""}},{"name":"run_command","args":{"CommandLine":"\"make\"","toolSummary":"\"Build it\""}}]}`,
		`{"step_index":6,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-11-20T15:01:02Z","content":""}`,
	} {
		for _, r := range d([]byte(l)) {
			st.apply(r)
		}
	}
	want := []Command{{Text: "make clean"}, {Text: "make", About: "Build it", Open: true}}
	if got := st.snapshot().Commands; !slices.Equal(got, want) {
		t.Errorf("commands %+v", got)
	}
}

// agy wraps a typed prompt in <USER_REQUEST> with metadata after it, and
// asks with ask_question, whose questions arg is a JSON-encoded list.
func TestAgyPromptAndQuestion(t *testing.T) {
	d := newAgyDecoder()
	lines := []string{
		`{"step_index":1,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-11-20T15:00:00Z","content":"<USER_REQUEST>\nAsk me which runner.\n</USER_REQUEST>\n<ADDITIONAL_METADATA>\nThe current local time is: 2026-11-20T10:00:00-05:00.\n</ADDITIONAL_METADATA>"}`,
		`{"step_index":2,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-20T15:00:01Z","tool_calls":[{"name":"ask_question","args":{"questions":"\"[{\\\"is_multi_select\\\":false,\\\"options\\\":[\\\"pytest\\\",\\\"unittest\\\"],\\\"question\\\":\\\"Which test runner?\\\"}]\""}}]}`,
	}
	st := newState()
	for _, l := range lines {
		for _, r := range d([]byte(l)) {
			st.apply(r)
		}
	}
	snap := st.snapshot()
	if len(snap.Steps) == 0 || snap.Steps[0].Text != "Ask me which runner." {
		t.Errorf("steps %+v", snap.Steps)
	}
	p := snap.Pending
	if p == nil || p.Tool != "AskUserQuestion" || p.Question != "Which test runner?" || len(p.Options) != 2 || p.Options[1].Label != "unittest" {
		t.Fatalf("pending %+v", p)
	}
}
