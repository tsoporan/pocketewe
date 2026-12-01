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
	// After a few seconds the queued line shows how long it has waited.
	timed := strings.Replace(screen, "? 1 question\n", "? 1 question · 15s\n", 1)
	if timed == screen {
		t.Fatal("fixture changed")
	}
	if q := Build("w1:p8", 3, timed, sessionAsk); q.Kind != KindAsk || q.ID != Build("w1:p8", 3, strings.Replace(timed, "15s", "16s", 1), sessionAsk).ID {
		t.Errorf("with its timer: %+v", q)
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

var longAsk = Pending{
	Question: "Before I change the date helper, should the receipts page, the invoice emails and the monthly export all switch to the new ISO format in this same change, or should I leave the export alone?",
	Options: []string{
		"Switch all three of them in this change, including the monthly export that finance reads",
		"Switch the receipts page and invoice emails now, and leave the monthly export for a later change",
	},
}

// A question and options that wrap on screen still match the session's.
func TestCodexLongQuestion(t *testing.T) {
	queued := Build("w1:p8", 3, fixture(t, "testdata/codex-queued.txt"), longAsk)
	if queued.Kind != KindAsk || queued.Open == nil {
		t.Fatalf("queued %+v", queued)
	}
	for _, f := range []string{"testdata/codex-long.txt", "testdata/codex-long-narrow.txt"} {
		screen := fixture(t, f)
		if !Opened(screen, queued) {
			t.Errorf("%s: not seen as the queued question opened", f)
		}
		q := Build("w1:p8", 3, screen, longAsk)
		if q.Kind != KindAsk || q.Title != longAsk.Question {
			t.Errorf("%s: open question %+v", f, q)
		}
		if got := labels(q); !slices.Equal(got, []string{"1=" + longAsk.Options[0], "2=" + longAsk.Options[1]}) {
			t.Errorf("%s: options %q", f, got)
		}
	}
	// Another question that happens to end the same way isn't it.
	other := longAsk
	other.Options = []string{"Switch all three", "Leave it"}
	if Opened(fixture(t, "testdata/codex-long.txt"), Build("w1:p8", 3, fixture(t, "testdata/codex-queued.txt"), other)) {
		t.Error("matched different options")
	}
}

// agy numbers its questions in the prompt; the sheet's title is the question.
func TestAgyQuestionTitle(t *testing.T) {
	q := Build("w1:p9", 1, fixture(t, "testdata/agy-question.txt"), Pending{})
	if q.Kind != KindAsk || q.Title != "Should add() in calc.py accept strings?" {
		t.Fatalf("question %+v", q)
	}
}

// The second of two questions opens after the first is answered, while the
// session's pending question is still the first: the screen's options,
// without "Other", and an id that doesn't tick with "Working (9s …)".
func TestCodexSecondQuestion(t *testing.T) {
	first := Pending{Question: "Which runner?", Options: []string{"pytest", "unittest"}}
	screen := fixture(t, "testdata/codex-question.txt")
	q := Build("w1:p8", 3, screen, first)
	if q.Kind != KindAsk || q.Title != "Should add() in calc.py also accept strings?" {
		t.Fatalf("question %+v", q)
	}
	if got := labels(q); !slices.Equal(got, []string{"1=Yes", "2=No"}) {
		t.Errorf("options %v", got)
	}
	later := strings.Replace(screen, "Working (9s", "Working (12s", 1)
	if Build("w1:p8", 3, later, first).ID != q.ID {
		t.Error("the id changed with the clock")
	}
}
