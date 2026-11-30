package server_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tsoporan/herdr-pocket/internal/fakeherdr"
	"github.com/tsoporan/herdr-pocket/internal/herdr"
	"github.com/tsoporan/herdr-pocket/internal/hub"
	"github.com/tsoporan/herdr-pocket/internal/server"
)

// codexAsking copies the fixture Codex home and has its thread ask the
// question the codex-*.txt screens show.
func codexAsking(t *testing.T) string {
	t.Helper()
	src := filepath.Join("..", "fakeherdr", "testdata", "codex")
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
		if strings.HasSuffix(p, "5f30.jsonl") {
			b = append(b, []byte(`{"timestamp":"2026-11-30T09:20:00.000Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","id":"u2","content":[{"type":"text","text":"Ask me first."}]}}}
{"timestamp":"2026-11-30T09:20:05.000Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"AgentMessage","id":"call_q1","phase":"final_answer","delivery":"async","content":[{"type":"Text","text":"Should add() in calc.py also accept strings?"}],"questions":[{"title":"Should add() in calc.py also accept strings?","options":["Yes","No"]}]}}}
`)...)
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

// codexQueued puts the fixture Codex agent (w4:p2) on its queued question;
// opened is the screen shift+left brings up.
func codexQueued(t *testing.T, e env, opened string) {
	t.Helper()
	if err := e.fake.SetTitle("w4:p2", "Format order dates | docs"); err != nil {
		t.Fatal(err)
	}
	if err := e.fake.SetStatus("w4:p2", herdr.StatusBlocked); err != nil {
		t.Fatal(err)
	}
	if err := e.fake.SetScreen("w4:p2", readFixture(t, "../answer/testdata/codex-queued.txt")); err != nil {
		t.Fatal(err)
	}
	e.fake.OnInput(func(in fakeherdr.Input) {
		if in.PaneID == "w4:p2" && slices.Equal(in.Keys, []string{"shift+left"}) {
			go e.fake.SetScreen("w4:p2", opened) // OnInput runs under the fake's lock
		}
	})
}

func codexKeys(e env) []string {
	var got []string
	for _, in := range inputs(e.fake, "w4:p2") {
		got = append(got, strings.Join(in.Keys, ","))
	}
	return got
}

// Codex's queued question: the app's buttons come from the thread; an
// answer opens it, checks it, then sends the digit.
func TestAnswerCodexQueuedQuestion(t *testing.T) {
	e := startWith(t, options{codexHome: codexAsking(t)})
	codexQueued(t, e, readFixture(t, "../answer/testdata/codex-question.txt"))
	c, _ := watch(t, e, "w4:p2")
	d := waitFor(t, c, "detail", func(d hub.Detail) bool { return d.Question != nil && d.Question.Kind == "ask" })
	q := d.Question
	if q.Title != "Should add() in calc.py also accept strings?" || len(q.Options) != 2 || q.Options[1].Label != "No" {
		t.Fatalf("question %+v", q)
	}
	send(t, c, map[string]string{"id": "a1", "type": "answer", "pane_id": "w4:p2", "question_id": q.ID, "option": "2"})
	if a := ack(t, c, "a1"); !a.OK {
		t.Fatalf("ack %+v", a)
	}
	if got := codexKeys(e); !slices.Equal(got, []string{"shift+left", "2"}) {
		t.Errorf("keys %q", got)
	}
}

// If what opens isn't the same question, no digit is sent.
func TestAnswerCodexStopsOnAnotherQuestion(t *testing.T) {
	e := startWith(t, options{codexHome: codexAsking(t)})
	other := strings.Replace(readFixture(t, "../answer/testdata/codex-question.txt"), "1. Yes", "1. Delete it", 1)
	codexQueued(t, e, other)
	c, _ := watch(t, e, "w4:p2")
	d := waitFor(t, c, "detail", func(d hub.Detail) bool { return d.Question != nil && d.Question.Kind == "ask" })
	send(t, c, map[string]string{"id": "a1", "type": "answer", "pane_id": "w4:p2", "question_id": d.Question.ID, "option": "1"})
	wantCode(t, ack(t, c, "a1"), server.CodeStopped)
	if got := codexKeys(e); !slices.Equal(got, []string{"shift+left"}) {
		t.Errorf("keys %q", got)
	}
}
