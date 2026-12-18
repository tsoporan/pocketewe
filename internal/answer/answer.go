// Package answer turns a blocked agent's visible screen into a question the
// app can answer with one option number.
//
// Parse reads the screen. Build merges in what the transcript knows about the
// pending call (Pending), maps Claude Code's permission labels to the app's
// plain ones, and computes the question id.
//
// One real Bash permission screen was read through herdr on 2026-11-21
// (structure only): a full-width ── rule, a "Bash command · <title>" header,
// the command on │-prefixed lines between two ╌ rules, a hint line or two,
// "Do you want to proceed?", then "❯ 1. Yes", "2. Yes, and don’t ask again
// for: <pattern> *", "3. No" and an "Esc to cancel · …" footer. Older Claude
// Code drew the same prompt in a │ box with "… commands in <dir>" and "No,
// and tell Claude what to do differently (esc)"; both parse.
//
// AskUserQuestion was read in an isolated herdr session on 2026-11-22: a tab row ("←  ☐ Fruit  ☒ Drink  ✔ Submit  →",
// or " ☐ Fruit" for one question), the question, the options with their
// descriptions, "N+1. Type something.", a rule, "N+2. Chat about this" and
// a footer. After the last of several questions comes "Review your answers"
// with "1. Submit answers" / "2. Cancel". Single choice and the review parse
// as KindAsk; pick-several (tick boxes) and previews ("n to add notes") are
// KindUnknown for now. Anything without a numbered list is KindUnknown too,
// and the app shows the screen and the quick keys instead.
//
// Antigravity CLI (agy) was read in an isolated herdr session on
// 2026-11-28: a "Command" header over a rule, "Reason: …", "Requesting
// permission for:" with the command under it, "Run this command?", then
// "> 1. Yes, run command", "2. Yes, and always allow in this conversation
// for commands that start with '<prefix>'", "3. Yes, and always allow for
// commands that start with '<prefix>' (Persist to settings.json)", "4. No,
// cancel" and an "↑/↓ Navigate · …" footer. A digit answers it at once, as
// in Claude Code; after "No" it waits for a message.
package answer

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Kind is what sort of question a screen holds.
type Kind string

const (
	KindPermission Kind = "permission" // Claude Code's "Do you want to …?" or agy's "Run this command?" approval
	KindAsk        Kind = "ask"        // AskUserQuestion, or any other numbered list
	KindUnknown    Kind = "unknown"    // no answerable list found, or a command that can't be shown
)

// Asker is who asks a question, and where that came from.
type Asker struct {
	// Evidence is harness.Evidence: "hook" or "records" when it is known,
	// "ambiguous" when Agents are all that could be asking, "screen" when
	// only the screen says anything, which is then Kind.
	Evidence string `json:"evidence"`
	// Main is set when the main agent asks; Agents are the subagents.
	Main   bool          `json:"main,omitempty"`
	Agents []AskingAgent `json:"agents,omitempty"`
	Kind   string        `json:"kind,omitempty"` // such as "general-purpose agent"
	Group  *AskingGroup  `json:"group,omitempty"`
	// You is the prompt of yours that led here, and YouAt when you sent it.
	You   string     `json:"you,omitempty"`
	YouAt *time.Time `json:"you_at,omitempty"`
	// Why is what the agent said just before it asked, and About the call's
	// own description.
	Why   string `json:"why,omitempty"`
	About string `json:"about,omitempty"`
	// Said is the last thing it said this turn, when there is no Why: work
	// came between, or its newest words aren't recorded yet.
	Said string `json:"said,omitempty"`
	// More is how many other prompts wait in the same pane behind this one.
	More int `json:"more,omitempty"`
}

// PlainName makes a name an agent was given safe to show beside a button: on
// one line, without characters that draw nothing or turn the text around, and
// short enough that what follows it is still seen. A model wrote it.
func PlainName(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case !unicode.IsPrint(r), strings.ContainsRune("\u115f\u1160\u2800\u3164\uffa0", r):
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > maxName {
		return strings.TrimRight(string(r[:maxName-1]), " ") + "…"
	}
	return s
}

// maxName bounds PlainName, in characters.
const maxName = 40

// Known reports whether it is certain who asks.
func (a *Asker) Known() bool { return a.Evidence == "hook" || a.Evidence == "records" }

// Who names the subagent that asks, or those that might: "cache or sync". It
// is "" for the main agent, and when nothing is known.
func (a *Asker) Who() string {
	if a.Main {
		return ""
	}
	names := make([]string, len(a.Agents))
	for i, ag := range a.Agents {
		names[i] = ag.Name
	}
	switch n := len(names); {
	case n == 0 && a.Kind != "":
		if strings.ContainsAny(strings.TrimLeft(a.Kind, `"`)[:1], "aeiouAEIOU") {
			return "An " + a.Kind
		}
		return "A " + a.Kind
	case n > 3:
		return fmt.Sprintf("One of %d agents", n)
	}
	return strings.Join(names, " or ")
}

// AskingAgent is a subagent that asks.
type AskingAgent struct {
	Name string `json:"name"`
	Type string `json:"type,omitempty"`
	Task string `json:"task,omitempty"`
}

// AskingGroup is the workflow the asking agent is part of, with the agents of
// its phase.
type AskingGroup struct {
	Name   string       `json:"name"`
	Phase  string       `json:"phase,omitempty"`
	Agents []GroupAgent `json:"agents"`
}

// GroupAgent is one agent of a group. State is "asking", "working" or "done".
type GroupAgent struct {
	Name  string `json:"name"`
	State string `json:"state"`
}

// TitleChange is the title of a permission to change a file, which Where names.
const TitleChange = "Allow this change?"

// Option is one answer button. Key is the digit to send.
type Option struct {
	Key       string `json:"key"`
	Label     string `json:"label"`
	Sub       string `json:"sub"`
	Primary   bool   `json:"primary"`
	NeedsNote bool   `json:"needs_note"`
	// Own is AskUserQuestion's "Type something." row: the note is the
	// answer, typed into the box the digit opens (see OwnBox).
	Own bool `json:"own"`
}

// Step is one question of a multi-question ask, from its tab row. Done is
// the tab's ☒: answered at least once.
type Step struct {
	Header string `json:"header"`
	Done   bool   `json:"done"`
}

// ReviewItem is one question and its answer on the review step.
type ReviewItem struct {
	Question string `json:"question"`
	Answer   string `json:"answer"`
}

// Question is the detail frame's question object.
type Question struct {
	ID      string   `json:"id"`
	Kind    Kind     `json:"kind"`
	Title   string   `json:"title"`
	Where   string   `json:"where"`
	Command *string  `json:"command"`
	LedHere *string  `json:"led_here"`
	Options []Option `json:"options"`
	// Context is what a permission for anything but a command is about: the
	// diff, the path or the URL, as the agent shows it. With a Command, it is
	// what the agent adds to it: a warning, or why it asks.
	Context string `json:"context,omitempty"`
	// Asker is nil for a CLI whose sessions pocketewe can't tell apart yet.
	Asker *Asker `json:"asker,omitempty"`
	// Screen is the dialog part of the screen (see DialogTail), or all of it
	// when an approval's context couldn't be read; only for KindUnknown: the
	// app shows it above the keys.
	Screen string `json:"screen,omitempty"`
	// Steps are an AskUserQuestion's tabs (one for a single question),
	// without the Submit tab. Review is set on the review step.
	Steps  []Step       `json:"steps,omitempty"`
	Review []ReviewItem `json:"review,omitempty"`
	// ScreenOnly is set when the command comes from the screen alone, in a
	// layout a command can imitate (agy's approval). The app may show it,
	// but nothing answers it without the app's own sheet in front of the
	// person: no notification buttons.
	ScreenOnly bool `json:"-"`
	// Open are the keys that bring the question up before an option's
	// digit is sent: Codex's question queued under its work (shift+left).
	// The digit goes only once the screen shows it (Opened).
	Open []string `json:"-"`
	// Prompt is PromptID, to tell one decision from the next. Exact is the
	// prompt's whole text as it is on screen, the same however often the hub
	// re-lists: no key is sent unless it still matches. Seen is when the hub
	// first saw it there since the agent's status last changed; Exact and Seen
	// together tell whether an answered prompt is still up, and an identical
	// one that follows from it.
	Prompt string    `json:"-"`
	Exact  string    `json:"-"`
	Seen   time.Time `json:"at"`
	// Amend is set when a note can go with a No (see note.go), and Amending
	// when its field is open already, at the computer: a digit would be typed
	// into it.
	Amend    bool `json:"-"`
	Amending bool `json:"-"`
}

// Pending is what the transcript knows about the call waiting on the user.
// Every field is optional.
type Pending struct {
	Command     string   // the exact Bash command
	Description string   // the Bash call's description
	Cwd         string   // where it runs, already in display form (such as ~/api)
	LedHere     string   // the agent's latest words before it stopped
	Question    string   // the question the agent asked with a tool, and its
	Options     []string // option labels (Codex's request_user_input)
	// Differs is set when the session's command has the screen's words but
	// other blank lines: then the screen doesn't show what would run.
	Differs bool
}

// RawOption is one numbered option as the screen shows it, with Claude
// Code's key hints such as "(esc)" removed. Detail holds the lines under it:
// a wrapped label for a permission prompt, a description for a question.
type RawOption struct {
	Key    string
	Label  string
	Detail []string
}

// Screen is a parsed visible screen.
type Screen struct {
	Kind    Kind
	Prompt  string // the line above the options, such as "Do you want to proceed?"
	Tool    string // the permission box header: "Bash command", "Edit file", …; toolCommand for agy
	Command string // for a Bash permission, the command shown in the box
	Target  string // for an edit permission, the file named in the prompt
	Context string // for any other permission, what it is about
	Note    string // what the agent adds to a command: a warning, or its reason
	// Unread is set for an approval whose command or context isn't whole on
	// the screen. Build then offers no buttons.
	Unread bool
	// Hidden is how many lines of the command the agent left off its end (agy:
	// "⋯ (3 lines hidden)").
	Hidden int
	// Dialog is the dialog's non-blank lines above the options, top first:
	// the header, the command or diff and the prompt.
	Dialog  []string
	Options []RawOption
	Steps   []Step       // an AskUserQuestion's tab row
	Review  []ReviewItem // set on its review step
	Own     string       // the key of its "Type something." row
	// From is who the header says asks: nothing for the main agent.
	From From
	// Pos and Of are the prompt's place among those waiting in the same pane,
	// as when several subagents ask at once ("2 of 3"); 1 and 1 without a
	// counter.
	Pos, Of int
}

// From is what a prompt's header says of who asks. Claude Code names a
// subagent's type or its workflow, never which of several it is.
type From struct {
	Other bool   // not the main agent
	Agent string // `from the general-purpose agent`
	Group string // `from the "offline-mode" workflow`
}

var headerFrom = regexp.MustCompile(` · from (?:the "(.+)" workflow$|the (.+) agent$)?`)

func readFrom(header string) From {
	m := headerFrom.FindStringSubmatch(header)
	if m == nil {
		return From{}
	}
	return From{Other: true, Group: m[1], Agent: m[2]}
}

// SameCommand reports whether screen, a command as a screen shows it, is
// exact. What an Allow runs depends on it, so they may differ only where the
// screen breaks a line: there exact can have a line break or a space, or
// nothing when the row is full and a word was cut. "rm a b" is not "rm ab".
func SameCommand(screen, exact string) bool {
	rows := strings.Split(strings.TrimSpace(screen), "\n")
	rest, full := strings.TrimSpace(exact), 0
	if rest == "" {
		return false
	}
	for i := range rows {
		rows[i] = strings.TrimSpace(rows[i])
		full = max(full, utf8.RuneCountInString(rows[i]))
	}
	blank, last := 0, 0 // blank rows since the last one with text, and its width
	for i, row := range rows {
		if row == "" {
			blank++
			continue
		}
		if i > 0 {
			trimmed := strings.TrimLeft(rest, " \t\r\n")
			gap := rest[:len(rest)-len(trimmed)]
			breaks := strings.Count(gap, "\n")
			switch {
			case blank > 0 && breaks != blank+1, blank == 0 && breaks > 1:
				return false // blank lines count: after a "\\" one ends the command
			case gap == "" && last < full:
				return false // the screen broke the line where exact goes on
			}
			rest = trimmed
		}
		blank, last = 0, utf8.RuneCountInString(row)
		for _, word := range strings.Fields(row) {
			// Between two words of a row both have space, of any width: a tab
			// shows as several.
			after, ok := strings.CutPrefix(strings.TrimLeft(rest, " \t"), word)
			if !ok {
				return false
			}
			rest = after
			row = strings.TrimLeft(strings.TrimPrefix(strings.TrimLeft(row, " \t"), word), " \t")
			if row != "" && strings.TrimLeft(rest, " \t") == rest {
				return false // the screen has a space where exact has none
			}
		}
	}
	return strings.TrimSpace(rest) == ""
}

// Shows reports whether exact is the command s asks about: the same one, or
// with lines hidden, one that starts the same and has as many more.
func (s Screen) Shows(exact string) bool {
	if s.Hidden == 0 {
		return SameCommand(s.Command, exact)
	}
	lines := strings.Split(strings.TrimRight(exact, " \t\r\n"), "\n")
	n := len(lines) - s.Hidden
	// The mark stands for the rest, so that blank lines before it count.
	return n > 0 && SameCommand(s.Command+"\n⋯", strings.Join(lines[:n], "\n")+"\n⋯")
}

// BlanksDiffer reports whether two commands have the same words but not the
// same blank lines, which can change what runs ("echo \\", then rm). Where the
// rows break is left out: that is the screen's doing.
func BlanksDiffer(a, b string) bool {
	squash := func(t string) (words, lines string) {
		for _, l := range trimBlank(strings.Split(t, "\n")) {
			if l = strings.Join(strings.Fields(l), ""); l == "" {
				lines += "\n"
			}
			words, lines = words+l, lines+l
		}
		return words, lines
	}
	aw, al := squash(a)
	bw, bl := squash(b)
	return aw != "" && aw == bw && al != bl
}

// HasText reports whether screen shows text, however it wraps it. It is for
// finding a question or a path, never for telling two commands apart.
func HasText(screen, text string) bool {
	squash := func(s string) string { return strings.Join(strings.Fields(s), "") }
	return text != "" && strings.Contains(squash(screen), squash(text))
}

var (
	// optionLine matches "❯ 1. Yes" and "  2) dev". herdr only sends single
	// digits, so options 10 and up are not matched.
	optionLine = regexp.MustCompile(`^(\s*(?:[❯›>▶]\s*)?)([1-9])[.)]\s+(\S.*)$`)
	keyHint    = regexp.MustCompile(`\s*\((?:esc|shift\+tab|tab|ctrl\+[a-z])\)$`)
	checkbox   = regexp.MustCompile(`^\[[ xX✔✓]\]`)
	editTarget = regexp.MustCompile(`^Do you want to (?:make this edit to|create|overwrite) (.+?)\?$`)
	alwaysFor  = regexp.MustCompile(`^Yes, and don['’]t ask again for:? (.+?)(?: commands in .+)?$`)
	// folderAccess is Claude Code's offer to open a whole folder.
	folderAccess = regexp.MustCompile(`^Yes, and always allow access to (.+) from this project$`)
	// startsWith is the prefix in agy's "always allow" labels.
	startsWith = regexp.MustCompile(`commands that start with ['‘](.+?)['’]`)
	// tabRow is an AskUserQuestion's tab row; tabItem is one tab in it.
	tabRow  = regexp.MustCompile(`^(?:←\s+)?[☐☒]\s+\S`)
	tabItem = regexp.MustCompile(`([☐☒✔])\s+(.+?)(?:\s{2,}|\s*→|$)`)
	tabGap  = regexp.MustCompile(`\s{2,}`)
	// reviewRow is an answer on 2.1.346's review step.
	reviewRow = regexp.MustCompile(`^(.+?):\s{2,}(\S.*)$`)
)

// ownRows are the labels of AskUserQuestion's own-answer row in single
// choice: until Claude Code 2.1.33x, and in 2.1.346.
var ownRows = []string{"Type something.", "Type something else"}

// submitRow is the first option of its review step.
const submitRow = "Submit answers"

const (
	// permissionFor is the line above the command in agy's approval.
	permissionFor = "Requesting permission for:"
	// toolCommand is the Tool of agy's command approval: like a Bash
	// permission, it runs the command shown.
	toolCommand = "Command"
)

// clean drops box borders and trailing space, keeping indentation outside
// a box.
func clean(line string) string {
	line = strings.TrimRight(line, " \t\r")
	if rest, ok := strings.CutPrefix(strings.TrimLeft(line, " "), "│"); ok {
		line = strings.TrimPrefix(rest, " ")
		line = strings.TrimRight(strings.TrimSuffix(line, "│"), " ")
	}
	return line
}

func indent(line string) int { return len(line) - len(strings.TrimLeft(line, " ")) }

// maxAfterOptions is how many non-blank lines may follow the options. A
// dialog's options sit at the bottom of the screen, under at most a footer
// and a rule (two lines on the real screen, one in the fixtures). This is a
// heuristic: it keeps a numbered list in the agent's earlier output from
// passing for the question when the dialog itself has no list.
const maxAfterOptions = 4

// Parse reads a visible screen. It uses the last run of options numbered
// 1, 2, 3, … on the screen, so an earlier numbered list in the agent's
// output is skipped, and only if it is near the bottom (maxAfterOptions).
func Parse(text string) Screen {
	if ownBoxFocused(text) {
		// A digit now types into the box instead of picking an option, so
		// the options mustn't show as buttons: the keys and the terminal
		// answer it. The own-answer flow reads the screen itself (OwnBox).
		return Screen{Kind: KindUnknown}
	}
	raw := strings.Split(text, "\n")
	lines := make([]string, len(raw))
	for i := range raw {
		lines[i] = clean(raw[i])
	}

	var block []RawOption
	var firstLine, bestFirst, bestEnd int
	var best []RawOption
	detailOpen := false // still in the lines directly under the last option
	optIndent := 0      // the column of the last option's digit
	for i, l := range lines {
		if m := optionLine.FindStringSubmatch(l); m != nil {
			n, _ := strconv.Atoi(m[2])
			label := keyHint.ReplaceAllString(m[3], "")
			switch {
			case n == 1:
				block, firstLine = []RawOption{{Key: m[2], Label: label}}, i
			case block != nil && n == len(block)+1:
				block = append(block, RawOption{Key: m[2], Label: label})
			default:
				block = nil
			}
			if len(block) >= 2 {
				best, bestFirst, bestEnd = block, firstLine, i
			}
			detailOpen, optIndent = block != nil, utf8.RuneCountInString(m[1])
			continue
		}
		if strings.TrimSpace(l) == "" {
			detailOpen = false
			continue
		}
		if detailOpen && indent(l) >= optIndent {
			last := &block[len(block)-1]
			last.Detail = append(last.Detail, keyHint.ReplaceAllString(strings.TrimSpace(l), ""))
			if len(block) >= 2 {
				bestEnd = i
			}
			continue
		}
		// Anything else ends the run: options must be adjacent, give or
		// take blank lines.
		block, detailOpen = nil, false
	}

	if best == nil || nonBlank(lines[bestEnd+1:]) > maxAfterOptions {
		return Screen{Kind: KindUnknown}
	}
	s := Screen{Kind: KindAsk, Options: best, Pos: 1, Of: 1}
	above := nonBlankAbove(lines, bestFirst)
	s.Dialog = slices.Clone(above)
	slices.Reverse(s.Dialog)
	if len(s.Dialog) > 0 {
		s.Dialog[0], s.Pos, s.Of = readHeader(s.Dialog[0])
		s.From = readFrom(s.Dialog[0])
	}
	if len(above) > 0 {
		s.Prompt = above[0]
	}
	for _, o := range best {
		if checkbox.MatchString(o.Label) {
			// A multi-select list: a digit toggles instead of answering.
			return Screen{Kind: KindUnknown}
		}
	}
	for _, l := range lines[bestFirst:] {
		if strings.Contains(strings.ToLower(l), "to add notes") {
			// Options with previews: a digit there did not answer.
			return Screen{Kind: KindUnknown}
		}
	}
	if s.readCodexApproval(raw[:bestFirst]) {
		return s
	}
	if strings.HasPrefix(s.Prompt, "Do you want to") && strings.HasPrefix(best[0].Label, "Yes") {
		s.Kind = KindPermission
		s.readBox(raw[:bestFirst])
		if m := editTarget.FindStringSubmatch(s.Prompt); m != nil {
			s.Target = m[1]
		}
		return s
	}
	if s.Prompt == agyRunPrompt || slices.Contains(above, permissionFor) && strings.HasPrefix(best[0].Label, "Yes") {
		s.Kind, s.Unread = KindPermission, true
		if cmd, note, hidden, ok := agyCommand(raw[:bestFirst]); ok {
			s.Tool, s.Command, s.Note, s.Hidden, s.Unread = toolCommand, cmd, note, hidden, false
		}
		return s
	}
	switch {
	case s.readAsk():
	case codexDialog(text):
		s.Prompt = paragraphAbove(lines, bestFirst)
	default:
		s.Unread = approves.MatchString(best[0].Label)
	}
	return s
}

// headerRight is what Claude Code puts at the right of a prompt's header: a
// key hint and, while several prompts wait, the counter. Read on 2026-12-18 in
// 2.1.351:
//
//	Bash command · from the general-purpose agent      ctrl+x r to report unwanted prompt · 1 of 2
//	Bash command · from the "offline-mode" workflow                                         2 of 2
var headerRight = regexp.MustCompile(`^(.+?)(?:\s{2,}ctrl\+x r to .+?)?(?:(?:\s{2,}|\s·\s)([1-9]\d*) of ([1-9]\d*))?$`)

// readHeader splits a prompt's header from what's at its right. The counter
// must not count as part of the prompt: "1 of 2" becomes "1 of 3" when one
// more agent asks, with the same prompt still up.
func readHeader(l string) (header string, pos, of int) {
	m := headerRight.FindStringSubmatch(l)
	if m == nil {
		return l, 1, 1
	}
	pos, _ = strconv.Atoi(m[2])
	of, _ = strconv.Atoi(m[3])
	if pos < 1 || of < pos {
		return m[1], 1, 1
	}
	return m[1], pos, of
}

// paragraphAbove joins the lines right above line i, up to a blank one.
func paragraphAbove(lines []string, i int) string {
	end := i
	for end > 0 && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}
	start := end
	for start > 0 && strings.TrimSpace(lines[start-1]) != "" {
		start--
	}
	return strings.Join(strings.Fields(strings.Join(lines[start:end], " ")), " ")
}

// agyRunPrompt is the prompt of agy's command approval.
const agyRunPrompt = "Run this command?"

// maxCommandLines bounds the agy command read from the screen.
const maxCommandLines = 12

// agyHidden is the last row of a command agy shortened.
var agyHidden = regexp.MustCompile(`^⋯ \((\d+) lines? hidden\)$`)

// agyCommand reads the command of agy's approval from the screen above its
// options. The command is what Allow runs, so it is read only when the
// dialog's frame is unambiguous: exactly one "Command" header over a rule,
// and exactly one "Requesting permission for:", on the whole screen, in that
// order; and no rule, box corner or header among the command's lines. A
// command can print any of those itself, and then a part of it could pass
// for the whole. Otherwise ok is false: the question gets no command and
// no Bash title. Even read, it is only the screen's word for the command,
// so the question is marked ScreenOnly and gets no push buttons.
//
// lines are the raw screen: its own lines start in the first column and the
// command's don't, so a frame drawn by the command, or inside another
// agent's prompt, isn't one either.
func agyCommand(lines []string) (cmd, note string, hidden int, ok bool) {
	header, marker, prompt := -1, -1, -1
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if (t == toolCommand || t == permissionFor || t == agyRunPrompt) && !firstColumn(l) {
			return "", "", 0, false
		}
		switch {
		case t == toolCommand && i+1 < len(lines) && fullRule(lines[i+1]) && firstColumn(lines[i+1]):
			if header >= 0 {
				return "", "", 0, false
			}
			header = i
		case t == permissionFor:
			if marker >= 0 {
				return "", "", 0, false
			}
			marker = i
		case t == agyRunPrompt:
			prompt = i
		}
	}
	// The frame must start below the screen's top line and fit in
	// maxAbove lines, with a command of at most maxCommandLines: a command
	// taller than the screen could push agy's own frame off the top and
	// print one of its own below.
	if header < 1 || marker < header || prompt < marker || prompt-header > maxAbove || prompt-marker-1 > maxCommandLines {
		return "", "", 0, false
	}
	var out []string
	rows := trimBlank(lines[marker+1 : prompt])
	for i, l := range rows {
		t := strings.TrimSpace(l)
		if t == "" {
			out = append(out, "") // it can change what runs
			continue
		}
		if firstColumn(l) {
			return "", "", 0, false
		}
		if m := agyHidden.FindStringSubmatch(t); m != nil {
			if n, err := strconv.Atoi(m[1]); err == nil && n > 0 && i == len(rows)-1 {
				hidden = n
				continue
			}
			return "", "", 0, false
		}
		if t == toolCommand || strings.HasPrefix(t, "╭") || strings.HasPrefix(t, "──") || strings.HasPrefix(t, "━━") {
			return "", "", 0, false
		}
		out = append(out, t)
	}
	if len(out) == 0 {
		return "", "", 0, false
	}
	return strings.Join(out, "\n"), prose(lines[header+2 : marker]), hidden, true
}

// readAsk reads a question asked with a tool, and reports whether it knows
// the layout: Claude Code's AskUserQuestion by its tab row, agy's by its
// "Question 1/2: ". Its prompt is then the whole question, however the
// screen wraps it. A plain numbered list has neither.
func (s *Screen) readAsk() bool {
	for _, o := range s.Options {
		if slices.Contains(ownRows, o.Label) {
			s.Own = o.Key
		}
	}
	for i, l := range s.Dialog {
		rest := s.Dialog[i+1:]
		if agyCounter.MatchString(l) {
			s.Prompt = strings.Join(s.Dialog[i:], " ")
			return true
		}
		steps, ok := readTabs(l)
		if !ok {
			continue
		}
		s.Steps = steps
		switch {
		case s.Options[0].Label == submitRow:
			s.readReview(rest)
			s.Own = ""
		case len(rest) > 0:
			s.Prompt = strings.Join(rest, " ")
		}
		return true
	}
	return false
}

// readTabs reads an AskUserQuestion's tab row: "←  ☒ Fruit  ☐ Drink  ✔ Submit  →"
// up to Claude Code 2.1.33x, "Ask  Fruit ✔   Drink   Submit" in 2.1.346,
// and for a single question "☐ Fruit" or "Ask · Fruit".
func readTabs(l string) (steps []Step, ok bool) {
	if tabRow.MatchString(l) {
		for _, m := range tabItem.FindAllStringSubmatch(l, -1) {
			if m[1] != "✔" || m[2] != "Submit" {
				steps = append(steps, Step{Header: m[2], Done: m[1] == "☒"})
			}
		}
		return steps, true
	}
	if h, one := strings.CutPrefix(l, "Ask · "); one {
		return []Step{{Header: strings.TrimSpace(h)}}, true
	}
	row, many := strings.CutPrefix(l, "Ask  ")
	if !many {
		return nil, false
	}
	tabs := tabGap.Split(strings.TrimSpace(row), -1)
	if len(tabs) < 2 || tabs[len(tabs)-1] != "Submit" {
		return nil, false
	}
	for _, t := range tabs[:len(tabs)-1] {
		h, done := strings.CutSuffix(t, " ✔")
		steps = append(steps, Step{Header: h, Done: done})
	}
	return steps, true
}

// readReview reads the review's answers: "● question" over "→ answer", or
// "Fruit:  Pear" in 2.1.346. A line that is neither goes on with the last.
func (s *Screen) readReview(lines []string) {
	s.Review = []ReviewItem{}
	for _, l := range lines {
		last := len(s.Review) - 1
		if q, ok := strings.CutPrefix(l, "● "); ok {
			s.Review = append(s.Review, ReviewItem{Question: q})
		} else if a, ok := strings.CutPrefix(l, "→ "); ok && last >= 0 {
			s.Review[last].Answer = a
		} else if m := reviewRow.FindStringSubmatch(l); m != nil {
			s.Review = append(s.Review, ReviewItem{Question: m[1], Answer: m[2]})
		} else if last >= 0 && s.Review[last].Answer != "" {
			s.Review[last].Answer += " " + l
		}
	}
}

func nonBlank(lines []string) int {
	n := 0
	for _, l := range lines {
		if strings.TrimSpace(l) != "" {
			n++
		}
	}
	return n
}

// maxAbove is how many lines nonBlankAbove reads up from the options.
const maxAbove = 40

// promptTop reports whether a line is the top of a prompt: a ── rule or a ╭
// box corner.
func promptTop(l string) bool {
	l = strings.TrimSpace(l)
	return strings.HasPrefix(l, "╭") || strings.HasPrefix(l, "──")
}

// nonBlankAbove returns the trimmed non-blank lines above line i, nearest
// first, up to the top of the prompt (a ── rule or a ╭ box corner), at most
// maxAbove of them.
func nonBlankAbove(lines []string, i int) []string {
	var out []string
	for j := i - 1; j >= 0 && len(out) < maxAbove; j-- {
		l := strings.TrimSpace(lines[j])
		if promptTop(l) {
			break
		}
		if l != "" {
			out = append(out, l)
		}
	}
	return out
}

// readBox finds what a Claude Code permission is for: a command, or
// anything else with its context. raw is the screen above the options.
func (s *Screen) readBox(raw []string) {
	f, ok := claudePrompt(raw)
	s.Tool, s.Unread = f.header, true
	switch {
	case !ok:
	case f.header == bashTool:
		if cmd, ok := unmark(f.body); ok && cmd != "" {
			s.Command, s.Note, s.Unread = cmd, prose(f.note), false
		}
	default:
		s.Context = f.text()
		s.Unread = s.Context == ""
	}
}

// Build parses screen and returns the question for the agent at paneID.
// seq is the hub's epoch for the agent, which changes with every status
// change and re-list the hub sees (see ID).
func Build(paneID string, seq uint64, screen string, p Pending) Question {
	s := Parse(screen)
	var open []string
	switch {
	case s.Kind == KindUnknown && codexQueued(screen):
		if qs, ok := codexAsk(p); ok {
			s, open = qs, []string{codexOpenKey}
		}
	case codexMatch(s, p):
		// Open: the session's words, whole (the screen wraps and cuts
		// them), without "Other", and no Dialog (it holds Codex's ticking
		// "Working (9s …)" line).
		s, _ = codexAsk(p)
	case s.Kind == KindAsk && codexDialog(screen):
		// Codex's dialog for a question the session doesn't name as
		// pending (the second of two): the screen's options.
		s.Dialog = nil
		if n := len(s.Options); n > 1 && s.Options[n-1].Label == "Other" {
			s.Options = s.Options[:n-1]
		}
	}
	prompt := PromptID(paneID, s)
	s.Unread = s.Unread || p.Differs
	if s.Hidden > 0 {
		// Whole from the session, or no button. The ids a key is checked
		// against hold all of it.
		if p.Command == "" {
			s.Command, s.Unread = fmt.Sprintf("%s\n⋯ (%d more not shown)", s.Command, s.Hidden), true
		} else {
			s.Command = p.Command
		}
	}
	q := Question{
		Open:    open,
		ID:      ID(paneID, seq, s),
		Prompt:  prompt,
		Exact:   exactID(paneID, s),
		Amend:   s.Kind == KindPermission && CanAmend(screen),
		Kind:    s.Kind,
		Where:   p.Cwd,
		Options: []Option{},
	}
	q.Amending = s.Kind == KindPermission && amending(screen)
	if led := cmp.Or(p.LedHere, p.Description); led != "" {
		q.LedHere = &led
	}
	bash := s.Kind == KindPermission && (s.Tool == bashTool || s.Tool == toolCommand || p.Command != "")
	if cmd := cmp.Or(p.Command, s.Command); bash && cmd != "" {
		q.Command = &cmd
		q.ScreenOnly = s.Tool == toolCommand && p.Command == ""
	}

	if s.Unread {
		// No button for what the app can't show (see context.go). The whole
		// screen, not its DialogTail, which a rule in a command could cut.
		q.Kind, q.Title = KindUnknown, s.Prompt
		q.Screen = strings.Join(trimScreen(screen), "\n")
		return q
	}

	switch s.Kind {
	case KindUnknown:
		q.Title = "Waiting for you"
		q.Screen = DialogTail(screen)
		return q
	case KindPermission:
		switch {
		case bash:
			q.Title, q.Context = "Allow this command?", s.Note
		case s.Target != "" || s.Tool == "Edit":
			q.Title, q.Context = TitleChange, s.Context
			if diff, ok := strings.CutPrefix(s.Context, s.Target+"\n"); ok && s.Target != "" {
				q.Context = strings.TrimLeft(diff, "\n") // Where names the file
			}
			q.Where = cmp.Or(s.Target, q.Where)
		default:
			q.Title, q.Context = s.Prompt, s.Context
			if s.Prompt == "Do you want to proceed?" {
				q.Title = s.Tool + "?"
			}
		}
	default:
		q.Title = agyCounter.ReplaceAllString(s.Prompt, "")
		if s.Review != nil {
			q.Title = "Send these answers?"
		}
	}
	q.Steps, q.Review = s.Steps, s.Review
	for i, o := range s.Options {
		opt := Option{Key: o.Key, Label: o.Label}
		switch {
		case s.Kind == KindPermission:
			opt.Primary = i == 0
			if len(o.Detail) > 0 {
				opt.Label = strings.Join(append([]string{o.Label}, o.Detail...), " ")
			}
			plainPermission(&opt, bash, s.Target != "" || s.Tool == "Edit")
		case s.Review != nil:
			plainReview(&opt)
		case o.Key == s.Own:
			opt.Label, opt.Own, opt.NeedsNote = "Your own answer", true, true
		default:
			opt.Sub = strings.Join(o.Detail, " ")
		}
		q.Options = append(q.Options, opt)
	}
	return q
}

// plainReview words the review step's two options as the mockup does. Verified 2026-11-23: 1 sends every answer;
// 2 drops the whole ask ("Declined to answer") and the agent waits.
func plainReview(o *Option) {
	switch o.Label {
	case submitRow:
		o.Label, o.Sub, o.Primary = "Send answers", "The agent gets them all at once", true
	case "Cancel":
		o.Label, o.Sub = "Cancel the question", "Drops every answer; the agent then waits for a message"
	}
}

// plainPermission maps Claude Code's permission labels to the mockup's. Labels it doesn't know are kept.
func plainPermission(o *Option, bash, edit bool) {
	label := o.Label
	switch {
	case label == "Yes" || label == "Yes, run command" || label == "Yes, proceed":
		o.Label = "Allow once"
		switch {
		case bash:
			o.Sub = "Runs this command now"
		case edit:
			o.Sub = "Makes this change now"
		default:
			o.Sub = "Allows it this time"
		}
	case strings.HasPrefix(label, "Yes, and don't ask again for commands that start with "), label == "Yes, and don't ask again for these files":
		o.Label = "Always allow"
		o.Sub = "Won’t ask again for " + strings.TrimPrefix(label, "Yes, and don't ask again for ")
	case strings.HasPrefix(label, "Yes, and switch to accept edits"):
		o.Label = "Allow all edits"
		o.Sub = "Won’t ask again for edits or common file commands this session"
	case strings.HasPrefix(label, "Yes, and switch to auto mode"):
		o.Label = "Allow, and switch to auto mode"
		o.Sub = "Auto mode decides the next ones for you"
	case strings.HasPrefix(label, "Yes, and don't ask again"), strings.HasPrefix(label, "Yes, and don’t ask again"):
		o.Label = "Always allow"
		if m := alwaysFor.FindStringSubmatch(label); m != nil {
			o.Sub = "Won’t ask again for " + strings.TrimRight(strings.TrimSuffix(m[1], "*"), " :") + " in this project"
		} else {
			o.Sub = "Won’t ask again for this in this project"
		}
	case folderAccess.MatchString(label):
		o.Label = "Always allow this folder"
		o.Sub = "Won’t ask again for access to " + folderAccess.FindStringSubmatch(label)[1] + " in this project"
	case strings.HasPrefix(label, "Yes, and always allow in this conversation"):
		o.Label = "Allow in this conversation"
		o.Sub = "Won’t ask again until the conversation ends"
		if m := startsWith.FindStringSubmatch(label); m != nil {
			o.Sub = "Won’t ask again for " + m[1] + " in this conversation"
		}
	case strings.HasPrefix(label, "Yes, and always allow"):
		o.Label = "Always allow"
		o.Sub = "Won’t ask again; saved in its settings"
		if m := startsWith.FindStringSubmatch(label); m != nil {
			o.Sub = "Won’t ask again for " + m[1] + "; saved in its settings"
		}
	case strings.HasPrefix(label, "Yes, allow all edits"):
		o.Label = "Allow all edits"
		o.Sub = "Won’t ask again for edits this session"
	case label == "No" || strings.HasPrefix(label, "No,"):
		// Plain "No" leaves the agent waiting for input too, so the note
		// can follow as a prompt either way.
		o.Label = "Don’t allow"
		o.Sub = "Then tell it what to do instead"
		o.NeedsNote = true
	}
}

// ID identifies a question by what the screen shows the user: the kind, the
// dialog above the options (the header, the command or the diff, and the
// prompt) and the options. So two prompts with the same options, such as two
// edit permissions for different files, get different ids. seq, the hub's
// epoch for the agent, makes a second, identical prompt a new question, so a
// double tap can't answer it. So does its place among the prompts waiting in
// the pane, which is all that tells two agents' identical asks apart on
// screen; how many wait is left out. The ❯ position and the transcript are
// left out too, so re-reading an unchanged prompt gives the same id; so is
// what a note field holds ("No, use …").
func ID(paneID string, seq uint64, s Screen) string {
	parts := []any{paneID, seq, s.Kind, s.Tool, s.Prompt, s.Target, s.Command, s.Context, s.Dialog, s.Pos}
	for _, o := range s.Options {
		if s.Kind == KindPermission && (o.Label == "No" || strings.HasPrefix(o.Label, "No, ")) {
			parts = append(parts, o.Key, "No")
			continue
		}
		parts = append(parts, o.Key, o.Label, o.Detail)
	}
	b, _ := json.Marshal(parts) // strings and numbers only; cannot fail
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:12])
}

// PromptID identifies what a prompt asks, without its options: they change
// while someone types a note into one.
//
// The text counts without its white space, rules and marks, which are drawn
// anew when the pane changes width. So "rm a b" and "rm ab" have the same
// one: it must never decide whether a key is sent (Question.Exact does).
func PromptID(paneID string, s Screen) string {
	drawn := strings.NewReplacer("│", "", "╌", "", "─", "")
	squash := func(t string) string { return strings.Join(strings.Fields(drawn.Replace(t)), "") }
	s.Options, s.Dialog = nil, []string{squash(strings.Join(s.Dialog, " "))}
	s.Prompt, s.Command, s.Context = squash(s.Prompt), squash(s.Command), squash(s.Context)
	return ID(paneID, 0, s)
}

// exactID is ID without the hub's epoch: the prompt and what each digit means,
// but for a note being typed into its No.
func exactID(paneID string, s Screen) string { return ID(paneID, 0, s) }

// On reports whether screen still shows q of the pane, whatever its cursor or
// its note field are doing.
func (q Question) On(paneID, screen string) bool { return exactID(paneID, Parse(screen)) == q.Exact }

// dialogFooters are the key hints an agent draws under a dialog that takes
// keys, lower-cased, and never under its plain prompt box.
//
//   - Claude Code: "Enter to select · Tab/Arrow keys to navigate · Esc to
//     cancel", "Enter to confirm · …", "Esc to cancel · Tab to amend" until
//     2.1.33x; in 2.1.346 "↑/↓ to navigate · enter to select · …", "tab to
//     amend · …" and, with the own-answer box focused (which herdr reports as
//     idle), "-- INSERT -- · enter to submit · …". An older review step has
//     no footer: "Submit answers" and "Review your answers" are its own rows.
//   - agy: "↑/↓ Navigate · …" under its menus. "esc to cancel" alone doesn't
//     count: it draws that while it works, too.
//   - Codex: "Press enter to confirm or esc to cancel" under an approval,
//     "enter submit · …" under a question.
var dialogFooters = []string{
	"enter to select", "enter to confirm", "enter to submit", "enter submit ", "tab to amend",
	"submit answers", "review your answers", "↑/↓ navigate", "↑/↓ to navigate",
}

// OwnBox reports whether the screen shows the own-answer row of option key
// focused for typing (a footer reading "-- INSERT --"), and what it holds:
// "" while it still reads "Type something.", else the typed text's first
// screen line. Verified 2026-11-23: the row's digit focuses it, typed text
// replaces the label, and Enter answers the tab with it.
func OwnBox(screen, key string) (text string, ok bool) {
	if !DialogOpen(screen) {
		return "", false
	}
	if !ownBoxFocused(screen) {
		return "", false
	}
	lines := strings.Split(strings.TrimRight(screen, "\n "), "\n")
	for _, l := range lines {
		rest, ok := strings.CutPrefix(strings.TrimSpace(clean(l)), "❯")
		if !ok {
			continue
		}
		if label, ok := strings.CutPrefix(strings.TrimSpace(rest), key+". "); ok {
			if label = strings.TrimSpace(label); slices.Contains(ownRows, label) {
				label = ""
			}
			return label, true
		}
	}
	return "", false
}

const (
	// dialogMinLines is how many non-blank lines must sit under a rule for
	// it to be a dialog's top: a rule inside a dialog (Claude Code draws one
	// above "Chat about this") has only a line or two under it.
	dialogMinLines = 6
	// dialogMaxLines bounds the tail when no rule is found.
	dialogMaxLines = 24
)

// DialogTail is the bottom of a screen from the top of the dialog down: the
// lines under the lowest full rule (a run of ─ or ━) that has at least
// dialogMinLines non-blank lines under it, else the last dialogMaxLines
// lines. Trailing spaces and blank lines at the end are dropped. A phone
// can't show a whole wide screen, and the dialog is what needs answering.
func DialogTail(screen string) string {
	lines := trimScreen(screen)
	start := max(len(lines)-dialogMaxLines, 0)
	below := 0
	for i := len(lines) - 1; i >= 0 && i >= len(lines)-2*dialogMaxLines; i-- {
		if fullRule(lines[i]) {
			if below >= dialogMinLines {
				start = i + 1
				break
			}
			continue
		}
		if strings.TrimSpace(lines[i]) != "" {
			below++
		}
	}
	lines = lines[start:]
	for len(lines) > 0 && lines[0] == "" {
		lines = lines[1:]
	}
	return strings.Join(lines, "\n")
}

// trimScreen is a screen's lines without trailing spaces or blank lines at
// either end.
func trimScreen(screen string) []string {
	lines := strings.Split(screen, "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " \t\r")
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	for len(lines) > 0 && lines[0] == "" {
		lines = lines[1:]
	}
	return lines
}

// fullRule reports whether a line is a horizontal rule at least 20 columns
// wide, drawn with ─ or ━.
func fullRule(l string) bool {
	l = strings.TrimSpace(l)
	return utf8.RuneCountInString(l) >= 20 && strings.Trim(l, "─━") == ""
}

// ownBoxFocused reports whether the footer, in the screen's last six lines,
// reads "-- INSERT --": a question's own-answer box has the keyboard.
func ownBoxFocused(screen string) bool {
	lines := strings.Split(strings.TrimRight(screen, "\n "), "\n")
	for i := len(lines) - 1; i >= 0 && i >= len(lines)-6; i-- {
		if strings.Contains(lines[i], "-- INSERT --") {
			return true
		}
	}
	return false
}

// DialogOpen reports whether the bottom of a visible screen shows a dialog
// that would take typed text or Enter as an answer, so a prompt must not be
// typed into it.
func DialogOpen(screen string) bool {
	lines := strings.Split(strings.TrimRight(screen, "\n "), "\n")
	seen := 0
	for i := len(lines) - 1; i >= 0 && seen < 6; i-- {
		l := strings.TrimSpace(lines[i])
		if l == "" {
			continue
		}
		seen++
		if strings.Contains(l, "Esc to cancel") {
			return true // Claude Code's older footers; agy's has a small "esc"
		}
		l = strings.ToLower(l)
		for _, f := range dialogFooters {
			if strings.Contains(l, f) {
				return true
			}
		}
	}
	return false
}
