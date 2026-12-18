package answer

// What the app offers, for every agent: an action needs its context. A
// question gets buttons only when the screen shows both whole: the choices,
// and what they act on.
//
//   - a command: the command, all of it (Question.Command);
//   - anything else that needs an OK, such as an edit, a file outside the
//     project or a web page: the prompt's own text, such as the diff, the
//     path or the URL (Question.Context);
//   - a question: its words (Question.Title).
//
// Anything else is KindUnknown: the agent's screen, the keys and the
// terminal. A layout nobody has read yet therefore starts there, and gains
// buttons once its reader can show the context.

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// approves matches the first option of a prompt that asks for an OK. In a
// list no reader knows, what it would OK isn't known either.
var approves = regexp.MustCompile(`(?i)^(yes|allow|approve|accept|proceed|continue|trust|run|ok)\b`)

// bashTool heads Claude Code's command approval.
const bashTool = "Bash command"

// claudeFrame is Claude Code's permission prompt:
//
//	────────
//	 Bash command
//	 Start a repository            about
//
//	╌╌╌╌╌╌╌╌
//	 cd /tmp && git init trial     body: a command, a diff, a URL
//	╌╌╌╌╌╌╌╌
//
//	 │ This command changes …      note, sometimes
//	 │ Approve only if …
//
//	 Do you want to proceed?
//
// Text that takes more than one row has a │ before each, a command's and a
// note's alike; a diff has line numbers instead.
type claudeFrame struct {
	header            string
	about, body, note []string
}

// claudePrompt reads the frame from the raw screen above the options. Its
// rules start in the first column and everything inside is indented, so
// nothing a command, a file or an argument prints can pass for a part of it.
// ok is false unless all of it, from its top rule down, is on the screen.
// Read on 2026-12-12 in Claude Code 2.1.346: commands (one row, wrapped, many
// lines, with a note, taller than the screen), an edit, a new file, a read
// outside the project and a web fetch.
func claudePrompt(raw []string) (f claudeFrame, ok bool) {
	raw = trimBlank(raw)
	prompt := len(raw) - 1
	top, dashes := prompt, []int{}
	for ; top >= 0; top-- {
		if l := raw[top]; strings.HasPrefix(l, "╌") {
			dashes = append(dashes, top)
		} else if firstColumn(l) {
			break
		}
	}
	if top < 0 || !fullRule(raw[top]) || top+1 >= prompt {
		return f, false
	}
	header, _, _ := readHeader(strings.TrimSpace(raw[top+1]))
	f.header, _, _ = strings.Cut(header, " · ")
	switch len(dashes) {
	case 0:
		f.about = raw[top+2 : prompt]
	case 2:
		f.about, f.body, f.note = raw[top+2:dashes[1]], raw[dashes[1]+1:dashes[0]], raw[dashes[0]+1:prompt]
	default:
		return f, false
	}
	return f, f.header != ""
}

// text is everything the frame says between its header and the question.
func (f claudeFrame) text() string {
	var parts []string
	for _, lines := range [][]string{f.about, f.body, f.note} {
		if t, _ := unmark(lines); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, "\n\n")
}

// unmark is text as the frame holds it, without the column of space it is
// indented by, or the │ before each row. ok is false when only some rows have
// the mark, which no text of one kind does.
func unmark(lines []string) (text string, ok bool) {
	lines = trimBlank(lines)
	out, marked := make([]string, len(lines)), 0
	for i, l := range lines {
		l = strings.TrimPrefix(strings.TrimRight(l, " \t\r"), " ")
		if rest, has := strings.CutPrefix(l, "│"); has {
			marked++
			l = strings.TrimPrefix(rest, " ")
		}
		out[i] = l
	}
	if marked != 0 && marked != len(lines) {
		return strings.Join(out, "\n"), false
	}
	return strings.Join(out, "\n"), true
}

// prose is a note's rows as one paragraph, without the "Reason: " Codex and
// agy put first.
func prose(lines []string) string {
	text, _ := unmark(lines)
	return strings.TrimPrefix(strings.Join(strings.Fields(text), " "), "Reason: ")
}

// trimBlank drops blank lines at either end.
func trimBlank(lines []string) []string {
	blank := func(l string) bool { return strings.TrimSpace(l) == "" }
	for len(lines) > 0 && blank(lines[0]) {
		lines = lines[1:]
	}
	for len(lines) > 0 && blank(lines[len(lines)-1]) {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// Codex CLI 0.177's approvals, read on 2026-12-12:
//
//	  Would you like to run the following command?
//
//	  Environment: local
//
//	  Reason: …
//
//	  $ touch made.txt
//	  ls
//
//	› 1. Yes, proceed (y)
//	  2. Yes, and don't ask again for commands that start with `touch` (p)
//	  3. No, and tell Codex what to do differently (esc)
//
// A digit answers at once. For an edit the change itself is above the
// prompt, under "• Edited notes.md (+1 -1)".
//
// Codex indents the whole prompt, a command's lines included, and starts its
// own output ("• …") in the first column. So with a line in the first column
// above the one title, the title is the prompt's own: a command tall enough
// to push the real one off the screen fills it with indented lines.
var (
	codexApproval = regexp.MustCompile(`^  Would you like to .+\?$`)
	// codexChange is the change's heading, with how many lines it adds and
	// removes; codexChanged is one of those lines.
	codexChange  = regexp.MustCompile(`^• .+ \(\+(\d+) -(\d+)\)$`)
	codexChanged = regexp.MustCompile(`^\s+\d+ ([+-])`)
	codexKey     = regexp.MustCompile(`\s+\([a-z]\)$`)
)

const (
	codexRun  = "Would you like to run the following command?"
	codexEdit = "Would you like to make the following edits?"
)

// firstColumn reports whether a line has text in the first column.
func firstColumn(l string) bool { return strings.TrimSpace(l) != "" && l[0] != ' ' && l[0] != '\t' }

// readCodexApproval fills s from a Codex approval, whose options start right
// after raw, and reports whether it is one. s is Unread unless one title is
// on the screen, under a line of Codex's own.
func (s *Screen) readCodexApproval(raw []string) bool {
	if s.Options[0].Label != "Yes, proceed (y)" {
		return false
	}
	title, titles := 0, 0
	for i, l := range raw {
		if codexApproval.MatchString(strings.TrimRight(l, " \t\r")) {
			title, titles = i, titles+1
		}
	}
	s.Kind, s.Unread = KindPermission, true
	if titles == 0 {
		s.Prompt = "Waiting for your OK" // its title is off the screen
		return true
	}
	s.Prompt = strings.TrimSpace(raw[title])
	for i := range s.Options {
		o := &s.Options[i]
		o.Label = codexKey.ReplaceAllString(strings.Join(append([]string{o.Label}, o.Detail...), " "), "")
		o.Detail = nil
	}
	details := trimBlank(raw[title+1:])
	s.Dialog = nil
	for _, l := range details {
		if l = strings.TrimSpace(l); l != "" {
			s.Dialog = append(s.Dialog, l)
		}
	}
	s.Dialog = append(s.Dialog, s.Prompt)
	if titles != 1 || len(details) == 0 || slices.ContainsFunc(details, firstColumn) || !slices.ContainsFunc(raw[:title], firstColumn) {
		return true
	}
	text := func(lines []string) string {
		out := make([]string, len(lines))
		for i, l := range lines {
			out[i] = strings.TrimPrefix(strings.TrimRight(l, " \t\r"), "  ")
		}
		return strings.Join(out, "\n")
	}
	switch s.Prompt {
	case codexRun:
		i := slices.IndexFunc(details, func(l string) bool { return strings.HasPrefix(l, "  $ ") })
		if i < 0 {
			return true
		}
		s.Tool, s.Command = toolCommand, strings.TrimPrefix(text(details[i:]), "$ ")
		if r := slices.IndexFunc(details[:i], func(l string) bool { return strings.HasPrefix(l, "  Reason: ") }); r >= 0 {
			s.Note = prose(details[r:i])
		}
		s.Unread = false
	case codexEdit:
		s.Tool = "Edit"
		change, ok := codexEdits(raw[:title])
		if !ok {
			return true
		}
		s.Context = text(details) + "\n\n" + text(change)
		s.Unread = false
	}
	return true // any other approval is in a layout nobody has read
}

// codexEdits is the change right above Codex's approval of it. ok is false
// unless every line its heading counts is there: Codex shortens a long one.
func codexEdits(raw []string) (change []string, ok bool) {
	above := trimBlank(raw)
	i := len(above) - 1
	for i >= 0 && strings.HasPrefix(above[i], "    ") {
		i--
	}
	if i < 0 {
		return nil, false
	}
	m := codexChange.FindStringSubmatch(strings.TrimRight(above[i], " \t\r"))
	if m == nil {
		return nil, false
	}
	added, removed := 0, 0
	for _, l := range above[i:] {
		if strings.TrimSpace(l) == "+ Show details" {
			continue
		}
		change = append(change, l)
		switch c := codexChanged.FindStringSubmatch(l); {
		case c == nil:
		case c[1] == "+":
			added++
		default:
			removed++
		}
	}
	return change, strconv.Itoa(added) == m[1] && strconv.Itoa(removed) == m[2]
}
