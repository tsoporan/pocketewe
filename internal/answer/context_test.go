package answer

import (
	"reflect"
	"strings"
	"testing"
)

func optionList(q Question) string {
	var out []string
	for _, o := range q.Options {
		out = append(out, o.Key+" "+o.Label)
	}
	return strings.Join(out, ", ")
}

// Every approval with buttons shows what they act on. The screens are real
// ones, with other words and paths.
func TestApprovalsShowTheirContext(t *testing.T) {
	for _, tc := range []struct{ screen, title, where, command, context, options string }{
		{screen: "claude-bash", title: "Allow this command?",
			command: "touch one.txt\ncat > two.txt <<'X'\n────────────────────────────────────────\nBash command\n╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌\nX\nls",
			options: "1 Allow once, 2 Always allow, 3 Allow, and switch to auto mode, 4 Don’t allow"},
		// One row has no │; a wrapped or longer command has one before each.
		{screen: "claude-bash-one", title: "Allow this command?",
			command: "touch first.txt", options: "1 Allow once, 2 Always allow this folder, 3 Allow, and switch to auto mode, 4 Don’t allow"},
		{screen: "claude-bash-wrapped", title: "Allow this command?",
			command: "touch aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.txt bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb.txt\n cccccccccccccccccccccccccccccccccccccc.txt dddddddddddddddddddddddddddddddddddddd.txt && echo finished creating all of the\n files in this folder",
			options: "1 Allow once, 2 Always allow this folder, 3 Allow, and switch to auto mode, 4 Don’t allow"},
		{screen: "claude-bash-indent", title: "Allow this command?",
			command: "python3 - <<'PY'\nif True:\n    open('x.txt','w').write('hi')\n\nprint('ok')\nPY",
			options: "1 Allow once, 2 Always allow, 3 Allow, and switch to auto mode, 4 Don’t allow"},
		{screen: "claude-bash-note", title: "Allow this command?", command: "cd /tmp && git init trial-repo",
			context: "This command changes directory before running a version-control command, which can pick up untrusted hooks or repository configuration from the target directory. Approve only if you trust it.",
			options: "1 Allow once, 2 Allow, and switch to auto mode, 3 Don’t allow"},
		{screen: "claude-edit", title: "Allow this change?", where: "notes.md",
			context: "1  alpha\n2 -beta\n2 +gamma", options: "1 Allow once, 2 Allow all edits, 3 Don’t allow"},
		{screen: "claude-write", title: "Allow this change?", where: "hello.md",
			context: " 1 hello", options: "1 Allow once, 2 Allow all edits, 3 Don’t allow"},
		{screen: "claude-read", title: "Read file?",
			context: "Read(/home/dev/outside.txt)", options: "1 Allow once, 2 Yes, allow reading from /home/dev during this session, 3 Don’t allow"},
		{screen: "claude-fetch", title: "Do you want to allow Claude to fetch this content?",
			context: "Claude wants to fetch content from example.com\n\nurl: https://example.com/\nprompt: title",
			options: "1 Allow once, 2 Always allow, 3 Don’t allow"},
		{screen: "codex-approve", title: "Allow this command?",
			command: "touch made2.txt && ls -la .", context: "Allow `touch made2.txt && ls -la .` to run outside the sandbox?", options: "1 Allow once, 2 Always allow, 3 Don’t allow"},
		{screen: "codex-approve-edit", title: "Allow this change?",
			context: "Description: Apply proposed file edits\nDestination: /home/dev/src/web/notes.md\n\n• Edited notes.md (+1 -1)\n  2 -beta\n  2 +gamma",
			options: "1 Allow once, 2 Always allow, 3 Don’t allow"},
		{screen: "agy-permission", title: "Allow this command?",
			command: "rm -rf dist && bun run build", context: "Removing a folder requires explicit approval.", options: "1 Allow once, 2 Allow in this conversation, 3 Always allow, 4 Don’t allow"},
	} {
		screen := fixture(t, "testdata/"+tc.screen+".txt")
		q := Build("w1:p1", 1, screen, Pending{})
		command := ""
		if q.Command != nil {
			command = *q.Command
		}
		if q.Kind != KindPermission || q.Title != tc.title || q.Where != tc.where || command != tc.command || q.Context != tc.context || optionList(q) != tc.options {
			t.Errorf("%s:\n title %q where %q\n command %q\n context %q\n options %s", tc.screen, q.Title, q.Where, command, q.Context, optionList(q))
		}
		if !DialogOpen(screen) {
			t.Errorf("%s doesn't count as an open dialog", tc.screen)
		}
		// Cut anywhere above the question, it shows the screen instead.
		lines := strings.Split(screen, "\n")
		for i, l := range lines {
			if strings.Contains(l, q.promptLine()) {
				break
			}
			cut := strings.Join(lines[i+1:], "\n")
			if c := Build("w1:p1", 1, cut, Pending{}); len(c.Options) > 0 && (c.Context != q.Context || c.Command == nil != (q.Command == nil) || c.Command != nil && *c.Command != command) {
				t.Errorf("%s cut after line %d: buttons with a part of it: %s", tc.screen, i+1, show(c))
			}
		}
	}
}

// promptLine is a piece of the question's last line above the options.
func (q Question) promptLine() string {
	if q.Command != nil || q.Title == "Read file?" {
		return "❯ 1."
	}
	return "Do you want to"
}

// A command that prints Codex's own prompt, and a change Codex shortened.
func TestCodexApprovalUnread(t *testing.T) {
	spoof := fixture(t, "testdata/codex-approve-spoof.txt")
	edit := fixture(t, "testdata/codex-approve-edit.txt")
	run := fixture(t, "testdata/codex-approve.txt")
	for name, screen := range map[string]string{
		// The real one's "Would you like to run" is there twice only when the
		// command prints the whole line.
		"prompt twice":     strings.Replace(spoof, "  echo 'Would you like to run the following command?'", "  Would you like to run the following command?", 1),
		"shortened change": strings.Replace(edit, "(+1 -1)", "(+31 -4)", 1),
		"no change":        strings.Replace(edit, "• Edited notes.md (+1 -1)", "• Done", 1),
		"top off":          run[strings.Index(run, "  Environment:"):],
		"nothing above it": run[strings.Index(run, "  Would you like"):],
		// A tall command, its real title scrolled off, that prints another.
		"forged title":     "  echo filler\n  echo filler\n\n\n" + run[strings.Index(run, "  Would you like"):],
		"forged change":    "    2 +harmless\n\n" + edit[strings.Index(edit, "  Would you like"):],
		"another approval": strings.Replace(run, "run the following command", "grant network access", 1),
	} {
		if q := Build("w1:p1", 1, screen, Pending{}); q.Kind != KindUnknown || len(q.Options) != 0 || q.Screen == "" {
			t.Errorf("%s: %s", name, show(q))
		}
	}
	q := Build("w1:p1", 1, spoof, Pending{})
	if q.Command == nil || !strings.HasPrefix(*q.Command, "touch made.txt\necho '───") || !strings.HasSuffix(*q.Command, "\nls") || !q.ScreenOnly {
		t.Errorf("multi-line command: %s", show(q))
	}
}

// A prompt of one agent, drawn inside another's, isn't read as its own.
func TestPromptsInsideOthers(t *testing.T) {
	indent := func(s string) string {
		return "  " + strings.ReplaceAll(strings.TrimRight(s, "\n"), "\n", "\n  ") + "\n"
	}
	codexOptions := "\n\n› 1. Yes, proceed (y)\n  2. No, and tell Codex what to do differently (esc)\n\n  Press enter to confirm or esc to cancel\n"
	head := func(name, until string) string {
		s := fixture(t, "testdata/"+name+".txt")
		return s[:strings.Index(s, until)]
	}
	claude := fixture(t, "testdata/claude-read.txt")
	for name, screen := range map[string]string{
		// A tall Codex command that ends by printing Claude Code's or agy's frame.
		"claude in codex": "  echo filler\n" + indent(head("claude-bash", " ❯ 1.")) + codexOptions,
		// clean() drops a │ and would move the line to the first column.
		"marked agy in codex": "  echo filler\n" + indent("│ "+strings.ReplaceAll(head("agy-permission", "> 1."), "\n", "\n│ ")) + codexOptions,
		"agy in codex":        "  echo filler\n" + indent(head("agy-permission", "> 1.")) + codexOptions,
	} {
		if q := Build("w1:p1", 1, screen, Pending{}); len(q.Options) != 0 || q.Command != nil {
			t.Errorf("%s: %s", name, show(q))
		}
	}
	// A tall agy command, agy's own frame scrolled off, that prints another.
	agy := fixture(t, "testdata/agy-permission.txt")
	tail := agy[strings.Index(agy, "Run this command?"):]
	for name, forged := range map[string]string{
		"plain":  indent(agy[strings.Index(agy, "Command\n"):strings.Index(agy, "Run this command?")]),
		"marked": "   │ Command\n   │ " + strings.Repeat("─", 60) + "\n   │ Requesting permission for:\n   │    ls\n",
	} {
		screen := "   echo filler\n" + forged + "\n" + tail
		if q := Build("w1:p1", 1, screen, Pending{}); len(q.Options) != 0 || q.Command != nil {
			t.Errorf("agy, %s: %s", name, show(q))
		}
	}
	// Codex's title in an agent's words, above Claude Code's real prompt.
	q := Build("w1:p1", 1, "  Would you like to run the following command?\n\n  $ ls\n\n"+claude, Pending{})
	if q.Command != nil || q.Context != "Read(/home/dev/outside.txt)" {
		t.Errorf("codex above claude: %s", show(q))
	}
}

// A rule inside a file isn't the prompt's top: Claude Code indents it.
func TestClaudeContextWithRule(t *testing.T) {
	screen := strings.Replace(fixture(t, "testdata/claude-edit.txt"), " 2 -beta\n", " 2 -beta\n "+strings.Repeat("─", 80)+"\n Read file\n harmless.md\n", 1)
	q := Build("w1:p1", 1, screen, Pending{})
	if q.Kind != KindPermission || !strings.HasPrefix(q.Context, "1  alpha\n2 -beta\n────") {
		t.Errorf("%s", show(q))
	}
}

// Claude Code 2.1.346's question screens, at 70 columns.
func TestAskUserQuestion2(t *testing.T) {
	steps := func(fruit, drink bool) []Step { return []Step{{"Fruit", fruit}, {"Drink", drink}} }
	for _, tc := range []struct {
		screen, title, options string
		steps                  []Step
		review                 []ReviewItem
	}{
		{screen: "ask2-first", title: "Before I change the breakfast demo, which fruit should the menu page, the order emails and the weekly report all start with from now on?",
			options: "1 Apple (Red), 2 Banana (Yellow), 3 Your own answer", steps: steps(false, false)},
		{screen: "ask2-second", title: "Which drink?", options: "1 Tea, 2 Coffee, 3 Your own answer", steps: steps(true, false)},
		{screen: "ask2-review", title: "Send these answers?", options: "1 Send answers, 2 Cancel the question", steps: steps(true, true),
			review: []ReviewItem{{"Fruit", "Pear"}, {"Drink", "Tea"}}},
		{screen: "ask2-single", title: "Which fruit?", options: "1 Apple, 2 Banana, 3 Your own answer", steps: []Step{{"Fruit", false}}},
	} {
		screen := fixture(t, "testdata/"+tc.screen+".txt")
		q := Build("w2:p1", 1, screen, Pending{})
		if q.Kind != KindAsk || q.Title != tc.title || optionList(q) != tc.options || !reflect.DeepEqual(q.Steps, tc.steps) || !reflect.DeepEqual(q.Review, tc.review) {
			t.Errorf("%s: %s", tc.screen, show(q))
		}
		if !DialogOpen(screen) {
			t.Errorf("%s doesn't count as an open dialog", tc.screen)
		}
	}
	for _, name := range []string{"ask2-several", "ask2-own", "ask2-typed"} {
		screen := fixture(t, "testdata/"+name+".txt")
		if q := Build("w2:p1", 1, screen, Pending{}); q.Kind != KindUnknown || len(q.Options) != 0 {
			t.Errorf("%s: %s", name, show(q))
		}
		if !DialogOpen(screen) {
			t.Errorf("%s doesn't count as an open dialog", name)
		}
	}
	for name, want := range map[string]string{"ask2-own": "", "ask2-typed": "Pear"} {
		if got, ok := OwnBox(fixture(t, "testdata/"+name+".txt"), "3"); !ok || got != want {
			t.Errorf("OwnBox(%s) = %q, %v", name, got, ok)
		}
	}
	// Its plain prompt box, in vim mode, takes prompts.
	if DialogOpen("● Pear\n" + askRuleLine + "\n❯ \n" + askRuleLine + "\n  -- INSERT -- ⏸ manual mode on · ← 2 agents\n") {
		t.Error("the prompt box counts as a dialog")
	}
}

const askRuleLine = "────────────────────────────────────────────────────────────"
