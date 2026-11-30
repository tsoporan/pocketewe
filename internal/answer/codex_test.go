package answer

import (
	"slices"
	"strings"
	"testing"
)

// Codex's question, as its session has it.
var sessionAsk = Pending{Question: "Should add() in calc.py also accept strings?", Options: []string{"Yes", "No"}}

func labels(q Question) []string {
	var out []string
	for _, o := range q.Options {
		out = append(out, o.Key+"="+o.Label)
	}
	return out
}

// Queued under the work, the question is answered from the session's
// options, after shift+left opens it.
func TestCodexQueuedQuestion(t *testing.T) {
	screen := fixture(t, "testdata/codex-queued.txt")
	q := Build("w1:p8", 3, screen, sessionAsk)
	if q.Kind != KindAsk || q.Title != sessionAsk.Question {
		t.Fatalf("question %+v", q)
	}
	if got := labels(q); !slices.Equal(got, []string{"1=Yes", "2=No"}) {
		t.Errorf("options %v", got)
	}
	if !slices.Equal(q.Open, []string{"shift+left"}) {
		t.Errorf("open %v", q.Open)
	}
	// The id doesn't follow the screen's ticking "Working (7s …)".
	later := strings.Replace(screen, "Working (7s", "Working (9s", 1)
	if Build("w1:p8", 3, later, sessionAsk).ID != q.ID {
		t.Error("the id changed with the clock")
	}

	// Without the session's question it stays unknown: the screen alone
	// doesn't say the options.
	if q := Build("w1:p8", 3, screen, Pending{}); q.Kind != KindUnknown || q.Open != nil {
		t.Errorf("without a session: %+v", q)
	}
}

// Open, the dialog parses from the screen; "Other" (a typed answer) isn't
// offered, and nothing needs opening.
func TestCodexOpenQuestion(t *testing.T) {
	q := Build("w1:p8", 3, fixture(t, "testdata/codex-question.txt"), sessionAsk)
	if q.Kind != KindAsk || q.Title != sessionAsk.Question || q.Open != nil {
		t.Fatalf("question %+v", q)
	}
	if got := labels(q); !slices.Equal(got, []string{"1=Yes", "2=No"}) {
		t.Errorf("options %v", got)
	}
	later := strings.Replace(fixture(t, "testdata/codex-question.txt"), "Working (9s", "Working (12s", 1)
	if Build("w1:p8", 3, later, sessionAsk).ID != q.ID {
		t.Error("the id changed with the clock")
	}
}

func TestCodexOpened(t *testing.T) {
	queued := Build("w1:p8", 3, fixture(t, "testdata/codex-queued.txt"), sessionAsk)
	if !Opened(fixture(t, "testdata/codex-question.txt"), queued) {
		t.Error("the open dialog is the queued question")
	}
	if Opened(fixture(t, "testdata/codex-queued.txt"), queued) {
		t.Error("still queued")
	}
	other := strings.Replace(fixture(t, "testdata/codex-question.txt"), "1. Yes", "1. Maybe", 1)
	if Opened(other, queued) {
		t.Error("different options")
	}
}
