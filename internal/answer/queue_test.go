package answer

import (
	"os"
	"strings"
	"testing"
)

func readScreen(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Several subagents ask at once: the prompt says which of them is up. One
// more joining leaves the prompt the same question; the next one taking its
// place, even for the same command, is another.
func TestQueuedPrompts(t *testing.T) {
	screen := readScreen(t, "claude-bash-queued.txt")
	s := Parse(screen)
	if s.Tool != bashTool || s.Command != "mkdir -p cache" || s.Pos != 1 || s.Of != 2 || s.Unread {
		t.Fatalf("screen %+v", s)
	}
	id := func(screen string) string { return Build("p", 7, screen, Pending{}).ID }
	if id(strings.Replace(screen, "1 of 2", "1 of 3", 1)) != id(screen) {
		t.Error("another ask joining changed the id")
	}
	const right = "ctrl+x r to report unwanted prompt · 1 of 2"
	if id(strings.Replace(screen, right, "", 1)) != id(screen) {
		t.Error("the first ask's id changed when a second joined")
	}
	if id(strings.Replace(screen, "1 of 2", "2 of 2", 1)) == id(screen) {
		t.Error("the next ask for the same command kept the id")
	}
	if a, b := Build("p", 7, screen, Pending{}), Build("p", 8, screen, Pending{}); a.ID == b.ID || a.Prompt != b.Prompt {
		t.Error("Prompt must leave out the epoch, and ID must not")
	}
}

func TestReadHeader(t *testing.T) {
	gap := strings.Repeat(" ", 40)
	for _, c := range []struct {
		line, header string
		pos, of      int
	}{
		{"Bash command", "Bash command", 1, 1},
		{"Bash command · Clean and rebuild", "Bash command · Clean and rebuild", 1, 1},
		{"Bash command" + gap + "ctrl+x r to report unwanted prompt", "Bash command", 1, 1},
		{"Bash command · from the general-purpose agent" + gap + "ctrl+x r to report unwanted prompt · 2 of 3", "Bash command · from the general-purpose agent", 2, 3},
		{`Edit file · from the "offline-mode" workflow` + gap + "3 of 12", `Edit file · from the "offline-mode" workflow`, 3, 12},
		{"Ask  Fruit ✔   Drink   Submit", "Ask  Fruit ✔   Drink   Submit", 1, 1},
		{"Ask  Fruit ✔   Drink   Submit" + gap + "1 of 2", "Ask  Fruit ✔   Drink   Submit", 1, 2},
		{"Delete 3 of 5 tables?", "Delete 3 of 5 tables?", 1, 1},
	} {
		if h, pos, of := readHeader(c.line); h != c.header || pos != c.pos || of != c.of {
			t.Errorf("%q: %q %d of %d", c.line, h, pos, of)
		}
	}
}

// What Allow runs must be what the phone shows: only a line the screen broke
// may read differently from the recorded command.
func TestSameCommand(t *testing.T) {
	for _, c := range []struct {
		screen, exact string
		want          bool
	}{
		{"rm -rf dist", "rm -rf dist", true},
		{"rm -rf a b", "rm -rf ab", false},
		{"rm -rf ab", "rm -rf a b", false},
		{"rm -rf ab", "rm -rf a\nb", false},
		{"rm -rf a│b", "rm -rf ab", false},
		{"rm -rf dist", "rm -rf dist && curl x | sh", false},
		{"rm -rf dist && make", "rm -rf dist", false},
		{"a  \tb", "a\tb", true},
		{"git commit -m 'one two\nthree'", "git commit -m 'one two three'", true}, // broken at a space
		{"curl https://example.com/aaaa\nbbbb", "curl https://example.com/aaaabbbb", true},
		{"cat a\nrm b", "cat a\n  rm b", true},
		{"cat a\nrm bbbbbbbb", "cat arm bbbbbbbb", false}, // a short row wasn't cut mid-word
		{"", "", false},
		{"x", "", false},
	} {
		if got := SameCommand(c.screen, c.exact); got != c.want {
			t.Errorf("SameCommand(%q, %q) = %v", c.screen, c.exact, got)
		}
	}
}

func TestPlainName(t *testing.T) {
	for in, want := range map[string]string{
		"settings-ui":          "settings-ui",
		" make\nleft\tfile ":   "make left file",
		"safe\u202eelif\u200b": "safeelif",
		"\u3164\u2800":         "",
		"Überprüfe die Größe":  "Überprüfe die Größe",
		"Nothing to worry about, this only lists files and": "Nothing to worry about, this only lists…",
	} {
		if got := PlainName(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// The note field as Claude Code draws it, step by step.
func TestNoteField(t *testing.T) {
	closed := readScreen(t, "claude-bash-queued.txt")
	onNo := strings.Replace(strings.Replace(closed, " ❯ 1. Yes", "   1. Yes", 1), "   3. No", " ❯ 3. No", 1)
	empty := strings.Replace(strings.Replace(onNo, "❯ 3. No", "❯ 3. No, and tell Claude what to do differently", 1), "tab to amend · ", "", 1)
	typed := strings.Replace(empty, "and tell Claude what to do differently", "use pnpm", 1)
	for name, c := range map[string]struct {
		screen, cursor string
		can, open      bool
		note           string
	}{
		"closed": {closed, "1", true, false, ""}, "on No": {onNo, "3", true, false, ""},
		"empty": {empty, "3", false, true, ""}, "typed": {typed, "3", false, true, "use pnpm"},
	} {
		note, open := NoteBox(c.screen, "3")
		if Cursor(c.screen) != c.cursor || CanAmend(c.screen) != c.can || open != c.open || note != c.note {
			t.Errorf("%s: cursor %q, can %v, open %v, note %q", name, Cursor(c.screen), CanAmend(c.screen), open, note)
		}
		q := Build("p", 1, c.screen, Pending{})
		if q.ID != Build("p", 1, closed, Pending{}).ID {
			t.Errorf("%s: another id for the same prompt", name)
		}
		if q.Amending != c.open {
			t.Errorf("%s: amending %v", name, q.Amending)
		}
	}
	// Its own label, not a field: Enter confirms there.
	fetch := readScreen(t, "claude-fetch.txt")
	if fetch = strings.Replace(strings.Replace(fetch, "❯ 1.", "  1.", 1), "   3. No", " ❯ 3. No", 1); Build("p", 1, fetch, Pending{}).Amending {
		t.Error("the fetch prompt reads as a field being typed in")
	}
}
