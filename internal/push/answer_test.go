package push

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tsoporan/pocketewe/internal/answer"
)

// The answer buttons (herd pass 1): a blocked alert for a Bash permission
// carries its two option keys, only for a subscription CanAct allows.

func bashQuestion() *answer.Question {
	cmd := "rm -rf dist && bun run build"
	return &answer.Question{ID: "q-bash", Kind: answer.KindPermission, Title: "Allow this command?", Command: &cmd, Options: []answer.Option{
		{Key: "1", Label: "Allow once"}, {Key: "2", Label: "Always allow"}, {Key: "3", Label: "Don’t allow", NeedsNote: true},
	}}
}

// answerRig is a rig whose Service has the answer hooks; the owner (and,
// with a question hook, anyone CanAct turns down: a reader) may view.
func answerRig(t *testing.T, question func(context.Context, string) (*answer.Question, error), canAct func(Who) bool) *rig {
	t.Helper()
	var canView func(Who) bool
	if question != nil {
		canView = func(w Who) bool { return w.Login == owner }
	}
	return viewRig(t, question, canAct, canView)
}

func viewRig(t *testing.T, question func(context.Context, string) (*answer.Question, error), canAct, canView func(Who) bool) *rig {
	t.Helper()
	r := newRig(t)
	svc, err := Open(t.TempDir(), Config{Origin: testOrigin, HTTPClient: r.ps.client(), Now: r.clk.Now, Logf: r.logs.Logf, Question: question, CanAct: canAct, CanView: canView})
	if err != nil {
		t.Fatal(err)
	}
	r.svc = svc
	return r
}

// alertOnce subscribes d as the owner, identifies it, blocks the agent and
// returns the one push.
func alertOnce(t *testing.T, r *rig, d *device) decoded {
	t.Helper()
	r.subscribe(d, noDesk())
	r.svc.Identify(owner, "phone", 1001, nil)
	r.svc.Observe([]Agent{with(blocked(1), "working", 1)})
	r.svc.Observe([]Agent{blocked(2)})
	got := r.decode(d, r.at(3*time.Second))
	if len(got) != 1 {
		t.Fatalf("got %d pushes, want 1", len(got))
	}
	return got[0]
}

func ownerOnly(w Who) bool { return w.Login == owner && w.UserID == 1001 }

func TestBlockedAlertCarriesAnswerKeys(t *testing.T) {
	var asked []string
	r := answerRig(t, func(_ context.Context, pane string) (*answer.Question, error) {
		asked = append(asked, pane)
		return bashQuestion(), nil
	}, ownerOnly)
	d := newDevice(t, "dev-a")
	got := alertOnce(t, r, d)
	want := answerKeys{PaneID: "w1-p2", QuestionID: "q-bash", Allow: "1", Deny: "3"}
	if got.msg.Answer == nil || *got.msg.Answer != want {
		t.Fatalf("answer %+v, want %+v", got.msg.Answer, want)
	}
	if got.msg.Body != "Wants to run: rm -rf dist && bun run build" {
		t.Errorf("body %q", got.msg.Body)
	}
	if len(asked) != 1 || asked[0] != "w1-p2" {
		t.Errorf("Question asked for %q", asked)
	}
}

func TestNoAnswerKeys(t *testing.T) {
	ask := &answer.Question{ID: "q-ask", Kind: answer.KindAsk, Title: "Which database first?", Options: []answer.Option{{Key: "1", Label: "staging"}, {Key: "2", Label: "dev"}}}
	edit := bashQuestion()
	edit.Command = nil
	edit.Title, edit.Where, edit.Context = "Allow this change?", "src/app.ts", " 2 -beta\n 2 +gamma"
	long := bashQuestion()
	command := "echo " + strings.Repeat("x", maxBody)
	long.Command = &command
	for _, c := range []string{"ls\n\n\nrm -rf dist", "ls" + strings.Repeat(" ", 40) + "; rm -rf dist", "a\nb\nc\nd\ne", "ls\r; rm",
		"ls\u00a0rm", "ls\u3000rm", "ls\u2028rm", "ls \u202emr", "ls\u200brm", "ls \u2800rm", "ls \u3164rm"} {
		q := bashQuestion()
		q.Command = &c
		if _, _, ok := NotifyKeys(q); ok {
			t.Errorf("%q gets buttons", c)
		}
	}
	warned := bashQuestion()
	warned.Context = strings.Repeat("Approve only if you trust it. ", 8)
	if _, _, ok := NotifyKeys(warned); ok {
		t.Error("a command gets buttons with its warning cut off")
	}
	warned.Context = "Approve only if you trust it."
	if _, _, ok := NotifyKeys(warned); !ok || !strings.HasSuffix(questionBody(warned), "\nApprove only if you trust it.") {
		t.Errorf("a short warning: buttons %v, body %q", ok, questionBody(warned))
	}
	short := "cd web &&\nbun test"
	two := bashQuestion()
	two.Command = &short
	if _, _, ok := NotifyKeys(two); !ok {
		t.Error("a two-line command gets no buttons")
	}
	noDeny := bashQuestion()
	noDeny.Options = noDeny.Options[:2]
	plain := "Asks you a question · orchard. Tap to answer."
	cases := []struct {
		name     string
		question func(context.Context, string) (*answer.Question, error)
		canAct   func(Who) bool
		body     string
	}{
		{"an AskUserQuestion", func(context.Context, string) (*answer.Question, error) { return ask, nil }, ownerOnly, "Which database first?"},
		{"an edit permission", func(context.Context, string) (*answer.Question, error) { return edit, nil }, ownerOnly, "Allow this change? src/app.ts\n 2 -beta\n 2 +gamma"},
		{"a command the notification would cut", func(context.Context, string) (*answer.Question, error) { return long, nil }, ownerOnly, clip("Wants to run: "+command, maxBody)},
		{"no Don't allow", func(context.Context, string) (*answer.Question, error) { return noDeny, nil }, ownerOnly, "Wants to run: rm -rf dist && bun run build"},
		{"no longer blocked", func(context.Context, string) (*answer.Question, error) { return nil, nil }, ownerOnly, plain},
		{"a failing Question", func(context.Context, string) (*answer.Question, error) {
			return nil, errors.New("herdr: invented failure")
		}, ownerOnly, plain},
		{"a reader", func(context.Context, string) (*answer.Question, error) { return bashQuestion(), nil }, func(Who) bool { return false }, "Wants to run: rm -rf dist && bun run build"},
		{"no hooks", nil, nil, plain},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := answerRig(t, tc.question, tc.canAct)
			got := alertOnce(t, r, newDevice(t, "dev-a"))
			if got.msg.Answer != nil || got.msg.Body != tc.body {
				t.Errorf("payload %+v, want body %q", got.msg, tc.body)
			}
		})
	}
}

// Someone who may no longer view the app (CanView false, or never
// identified) gets the plain body, not the command.
func TestNoTextWithoutView(t *testing.T) {
	q := func(context.Context, string) (*answer.Question, error) { return bashQuestion(), nil }
	r := viewRig(t, q, ownerOnly, func(Who) bool { return false })
	got := alertOnce(t, r, newDevice(t, "dev-a"))
	if got.msg.Body != "Asks you a question · orchard. Tap to answer." {
		t.Errorf("payload %+v", got.msg)
	}
}

// A Question that ignores its context still can't hold the alert past
// questionTimeout; the alert goes without buttons.
func TestSlowQuestionStillSends(t *testing.T) {
	old := questionTimeout
	questionTimeout = 50 * time.Millisecond
	t.Cleanup(func() { questionTimeout = old })
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	r := answerRig(t, func(context.Context, string) (*answer.Question, error) {
		<-release
		return bashQuestion(), nil
	}, ownerOnly)
	start := time.Now()
	got := alertOnce(t, r, newDevice(t, "dev-a"))
	if got.msg.Answer != nil {
		t.Errorf("answer %+v from a timed-out Question", got.msg.Answer)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("the alert took %v", d)
	}
	if !strings.Contains(r.logs.String(), "timed out") {
		t.Errorf("logs %q", r.logs.String())
	}
}

// CanAct sees the identity Identify stored, and it survives a restart.
func TestIdentifyIsStored(t *testing.T) {
	r := newRig(t)
	d := newDevice(t, "dev-a")
	r.subscribe(d, noDesk())
	r.svc.Identify(owner, "phone", 1001, []string{"tag:phone"})
	r.svc.Identify(owner, "laptop", 7, nil) // another device: not this one
	var seen []Who
	svc, err := Open(r.dir, Config{Origin: testOrigin, HTTPClient: r.ps.client(), Now: r.clk.Now,
		Question: func(context.Context, string) (*answer.Question, error) { return bashQuestion(), nil },
		CanAct:   func(w Who) bool { seen = append(seen, w); return true }})
	if err != nil {
		t.Fatal(err)
	}
	r.svc = svc
	r.svc.Observe([]Agent{with(blocked(1), "working", 1)})
	r.svc.Observe([]Agent{blocked(2)})
	if got := r.decode(d, r.at(3*time.Second)); len(got) != 1 || got[0].msg.Answer == nil {
		t.Fatalf("pushes %+v", got)
	}
	if len(seen) != 1 || seen[0].Login != owner || seen[0].Node != "phone" || seen[0].UserID != 1001 || len(seen[0].Tags) != 1 {
		t.Errorf("CanAct saw %+v", seen)
	}
}

func TestNotifyKeys(t *testing.T) {
	if a, d, ok := NotifyKeys(bashQuestion()); !ok || a != "1" || d != "3" {
		t.Errorf("bash: %q %q %v", a, d, ok)
	}
	straight := bashQuestion()
	straight.Options[2].Label = "Don't allow" // not the label answer.Build writes
	if _, _, ok := NotifyKeys(straight); ok {
		t.Error("an unknown deny label passed")
	}
	moved := bashQuestion()
	moved.Options[0].Label, moved.Options[1].Label = moved.Options[1].Label, moved.Options[0].Label
	if _, _, ok := NotifyKeys(moved); ok {
		t.Error("Allow once as option 2 passed")
	}
	if _, _, ok := NotifyKeys(nil); ok {
		t.Error("nil passed")
	}
	// agy's command approval: its command is only the screen's word, in a
	// layout a command can imitate, so no buttons; with the command from
	// its session (Pending), Allow once is 1 and Don't allow is 4.
	screen, err := os.ReadFile(filepath.Join("..", "answer", "testdata", "agy-permission.txt"))
	if err != nil {
		t.Fatal(err)
	}
	agy := answer.Build("w1:p1", 1, string(screen), answer.Pending{})
	if _, _, ok := NotifyKeys(&agy); ok || agy.Command == nil {
		t.Errorf("agy from the screen alone: buttons %v, command %v", ok, agy.Command)
	}
	agy = answer.Build("w1:p1", 1, string(screen), answer.Pending{Command: "rm -rf dist && bun run build"})
	if a, d, ok := NotifyKeys(&agy); !ok || a != "1" || d != "4" {
		t.Errorf("agy with its session's command: %q %q %v", a, d, ok)
	}
}
