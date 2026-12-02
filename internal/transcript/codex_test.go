package transcript

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const codexSession = "0b7d3e41-6a2c-4f19-8d05-2e9a7c1b5f30"

// codexHome copies the fixture Codex home into a temp dir, so a test can append.
func codexHome(t *testing.T) string {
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

func codexRollout(home string) string {
	return filepath.Join(home, "sessions", "2026", "11", "30", "rollout-2026-11-30T09-12-00-"+codexSession+".jsonl")
}

func appendLines(t *testing.T, path string, lines ...string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, l := range lines {
		if _, err := f.WriteString(l + "\n"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCodexFinishedTurn(t *testing.T) {
	r := NewCodexReader(codexHome(t))
	snap, err := r.Read(codexSession)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Title != "Format order dates" {
		t.Errorf("title %q", snap.Title)
	}
	if snap.Cwd != "/home/dev/src/docs" {
		t.Errorf("cwd %q", snap.Cwd)
	}
	want := "Added `formatOrderDate` in `src/dates.ts`, with tests.\n\nShould I switch the receipts page to it, or leave that for later?"
	if snap.LastMessage != want {
		t.Errorf("last message %q", snap.LastMessage)
	}
	if !snap.LastAsks {
		t.Errorf("the last message asks: %+v", snap)
	}
	if snap.Pending != nil {
		t.Errorf("pending %+v", snap.Pending)
	}
	// The injected AGENTS.md message is not a prompt; the typed one is.
	var kinds []StepKind
	for _, s := range snap.Steps {
		kinds = append(kinds, s.Kind)
	}
	if len(kinds) != 4 || kinds[0] != KindYou || kinds[1] != KindOK || kinds[2] != KindOK || kinds[3] != KindFail {
		t.Fatalf("steps %+v", snap.Steps)
	}
	if snap.Steps[0].Text != "Add a helper that formats order dates." {
		t.Errorf("prompt step %q", snap.Steps[0].Text)
	}
}

func TestCodexQuestion(t *testing.T) {
	home := codexHome(t)
	r := NewCodexReader(home)
	appendLines(t, codexRollout(home),
		`{"timestamp":"2026-11-30T09:20:00.000Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","id":"u2","client_id":"c2","content":[{"type":"text","text":"Switch the receipts page too."}]}}}`,
		`{"timestamp":"2026-11-30T09:20:05.000Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"AgentMessage","id":"call_q1","phase":"final_answer","delivery":"async","content":[{"type":"Text","text":"Which date style?\n- 30 Nov 2026\n- 2026-11-30"}],"questions":[{"title":"Which date style?","options":["30 Nov 2026","2026-11-30"]}]}}}`,
		`{"timestamp":"2026-11-30T09:20:06.000Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"Extension","kind":"clock.sleep","id":"s1","durationMs":60000}}}`,
	)
	snap, err := r.Read(codexSession)
	if err != nil {
		t.Fatal(err)
	}
	p := snap.Pending
	if p == nil || p.Tool != "AskUserQuestion" || p.Question != "Which date style?" {
		t.Fatalf("pending %+v", p)
	}
	if len(p.Options) != 2 || p.Options[0].Label != "30 Nov 2026" || p.Options[1].Label != "2026-11-30" {
		t.Errorf("options %+v", p.Options)
	}

	// The reply closes the question, in the same turn.
	appendLines(t, codexRollout(home),
		`{"timestamp":"2026-11-30T09:20:30.000Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","id":"u3","client_id":"c3","content":[{"type":"text","text":"<send_user_message_question_reply>\n[{\"answer\":\"2026-11-30\",\"question\":\"Which date style?\"}]\n</send_user_message_question_reply>"}]}}}`,
		`{"timestamp":"2026-11-30T09:20:40.000Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"AgentMessage","id":"m3","phase":"final_answer","content":[{"type":"Text","text":"The receipts page now shows 2026-11-30."}]}}}`,
	)
	snap, err = r.Read(codexSession)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Pending != nil {
		t.Errorf("pending after reply %+v", snap.Pending)
	}
	if snap.LastMessage != "The receipts page now shows 2026-11-30." {
		t.Errorf("last message %q", snap.LastMessage)
	}
	for _, s := range snap.Steps {
		if s.Kind == KindYou && s.Text != "Add a helper that formats order dates." && s.Text != "Switch the receipts page too." {
			t.Errorf("the reply became a prompt: %+v", s)
		}
	}
}

func TestCodexFind(t *testing.T) {
	r := NewCodexReader(codexHome(t))
	cases := []struct {
		cwd, title, want string
	}{
		// The root thread, not the Guardian thread that shares its name.
		{"/home/dev/src/docs", "Format order dates | docs", codexSession},
		// Waiting on the person, Codex puts its state in front.
		{"/home/dev/src/docs", "[ . ] Action Required | Format order dates | docs", codexSession},
		{"/home/dev/other", "Format order dates | other", ""},
		{"/home/dev/src/docs", "docs", ""}, // not named yet
		{"/home/dev/src/docs", "Something else | docs", ""},
		{"/home/dev/src/docs", "", ""},
	}
	for _, c := range cases {
		if got := r.Find(c.cwd, c.title); got != c.want {
			t.Errorf("Find(%q, %q) = %q, want %q", c.cwd, c.title, got, c.want)
		}
	}
}

func TestCodexFindAmbiguous(t *testing.T) {
	home := codexHome(t)
	other := "0b7d3e41-6a2c-4f19-8d05-2e9a7c1b5f31"
	p := filepath.Join(home, "sessions", "2026", "11", "30", "rollout-2026-11-30T10-00-00-"+other+".jsonl")
	meta := `{"timestamp":"2026-11-30T10:00:00.000Z","type":"session_meta","payload":{"id":"` + other + `","cwd":"/home/dev/src/docs","thread_source":"user"}}` + "\n"
	if err := os.WriteFile(p, []byte(meta), 0o644); err != nil {
		t.Fatal(err)
	}
	appendLines(t, filepath.Join(home, "session_index.jsonl"),
		`{"id":"`+other+`","thread_name":"Format order dates","updated_at":"2026-11-30T10:00:01.000Z"}`)
	r := NewCodexReader(home)
	if got := r.Find("/home/dev/src/docs", "Format order dates | docs"); got != "" {
		t.Errorf("two root threads share the name and cwd, got %q", got)
	}
}

// A prompt with images from the app shows each as "[image]", whole, however
// long the uploads folder's path.
func TestPromptImages(t *testing.T) {
	home := codexHome(t)
	long := "/home/dev/" + strings.Repeat("deep/", 30) + "uploads/"
	appendLines(t, codexRollout(home),
		`{"timestamp":"2026-11-30T09:20:00.000Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","id":"u2","client_id":"c2","content":[{"type":"text","text":"Why is this off? `+long+`k3x7q2mw7tabcdef.png `+long+`zz2345abcdefghij.jpg"}]}}}`)
	snap, err := NewCodexReader(home).Read(codexSession)
	if err != nil {
		t.Fatal(err)
	}
	var got string
	for _, s := range snap.Steps {
		if s.Kind == KindYou {
			got = s.Text
		}
	}
	if got != "Why is this off? [image] [image]" {
		t.Errorf("prompt step %q", got)
	}
}
