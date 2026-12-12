package usage

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func raw(s string) json.RawMessage { return json.RawMessage(s) }

func lines(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
}

func TestEventsAreOnePrivateLineEach(t *testing.T) {
	dir := t.TempDir()
	// A file left with a wider mode is tightened.
	if err := os.WriteFile(filepath.Join(dir, File), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	l, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	err = l.Events("phone", []json.RawMessage{
		raw(`{"n":1,"type":"tap",` + "\n" + `"what":"Show terminal"}`),
		raw(`"not an object"`),
		raw(`{"big":"` + strings.Repeat("x", MaxEvent) + `"}`),
		raw(`{"n":2}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	got := lines(t, filepath.Join(dir, File))
	if len(got) != 2 || !strings.HasSuffix(got[0], `"node":"phone","event":{"n":1,"type":"tap","what":"Show terminal"}}`) || !strings.HasSuffix(got[1], `"event":{"n":2}}`) {
		t.Fatalf("lines %q", got)
	}
	for range 2 { // sent again: the phone couldn't tell it arrived
		if err := l.Feedback("phone", Note{ID: "a", At: "2026-12-12T10:00:00Z", Text: "Too small\nto read", Context: raw(`{"view":"list"}`)}); err != nil {
			t.Fatal(err)
		}
	}
	got = lines(t, filepath.Join(dir, FeedbackFile))
	if len(got) != 1 || !strings.HasSuffix(got[0], `"node":"phone","id":"a","at":"2026-12-12T10:00:00Z","text":"Too small\nto read","context":{"view":"list"}}`) {
		t.Fatalf("notes %q", got)
	}
	for _, name := range []string{File, FeedbackFile} {
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v %v", name, info.Mode(), err)
		}
	}
}

func TestTooManyEventsAreCut(t *testing.T) {
	dir := t.TempDir()
	l, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	many := make([]json.RawMessage, MaxEvents+5)
	for i := range many {
		many[i] = raw(fmt.Sprintf(`{"n":%d}`, i))
	}
	if err := l.Events("phone", many); err != nil {
		t.Fatal(err)
	}
	if got := lines(t, filepath.Join(dir, File)); len(got) != MaxEvents {
		t.Fatalf("%d lines", len(got))
	}
}

// The log keeps one old file, so it can't grow without end, and goes on
// after a restart from the size it had.
func TestUsageIsBounded(t *testing.T) {
	dir := t.TempDir()
	for run := range 3 {
		l, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		l.max = 1000
		for i := range 20 {
			if err := l.Events("phone", []json.RawMessage{raw(fmt.Sprintf(`{"run":%d,"n":%d}`, run, i))}); err != nil {
				t.Fatal(err)
			}
		}
		if err := l.Close(); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{File, OldFile} {
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if info.Size() == 0 || info.Size() > 1000 {
			t.Errorf("%s: %d bytes", name, info.Size())
		}
	}
	got := lines(t, filepath.Join(dir, File))
	if !strings.Contains(got[len(got)-1], `"run":2,"n":19`) {
		t.Errorf("the last line is %s", got[len(got)-1])
	}
}
