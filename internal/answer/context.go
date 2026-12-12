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

// claudePrompt reads Claude Code's prompt for anything but a command, from
// the raw screen above the options:
//
//	────────
//	 Edit file
//	 notes.md
//	╌╌╌╌╌╌╌╌
//	 1  alpha
//	 2 -beta
//	 2 +gamma
//	╌╌╌╌╌╌╌╌
//	 Do you want to make this edit to notes.md?
//
// Its rules start in the first column and everything inside is indented, so
// a rule in a file or an argument can't pass for the top. ok is false unless
// the top is on the screen. Read on 2026-12-12 in Claude Code 2.1.346, for an
// edit, a new file, a read outside the project and a web fetch.
func claudePrompt(raw []string) (header, body string, ok bool) {
	end := len(raw) - 1
	for end >= 0 && strings.TrimSpace(raw[end]) == "" {
		end--
	}
	top := end
	for ; top >= 0; top-- {
		l := strings.TrimRight(raw[top], " \t\r")
		if strings.HasPrefix(l, "──") {
			break
		}
		if l != "" && !strings.HasPrefix(l, " ") && !strings.HasPrefix(l, "╌") {
			return "", "", false
		}
	}
	if top < 0 || !fullRule(raw[top]) || top+1 >= end {
		return "", "", false
	}
	header, _, _ = strings.Cut(strings.TrimSpace(raw[top+1]), " · ")
	var out []string
	for _, l := range raw[top+2 : end] {
		if !strings.HasPrefix(l, "╌") {
			out = append(out, strings.TrimPrefix(strings.TrimRight(l, " \t\r"), " "))
		}
	}
	body = strings.Join(trimBlank(out), "\n")
	return header, body, header != "" && body != ""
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
