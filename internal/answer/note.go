package answer

import (
	"regexp"
	"strings"
)

// Claude Code's permission prompts take a note with the answer: "tab to
// amend" in the footer. Tried on a subagent's prompt in 2.1.351 on 2026-12-18:
//
//	❯ 4. No                                            tab, with the cursor here
//	❯ 4. No, and tell Claude what to do differently    the field, empty
//	❯ 4. No, Use the name better.txt instead           typed; enter answers
//
// The agent that asked gets it ("The user said: …"), a subagent too, where a
// message typed afterwards would go to the main agent. "tab to amend" is gone
// from the footer while the field is open, and herdr still says blocked.

const (
	amendHint = "tab to amend"
	noteEmpty = "and tell Claude what to do differently"
)

// cursorRow is the option the cursor is on.
var cursorRow = regexp.MustCompile(`(?m)^\s*[❯›>]\s*([1-9])[.)]\s+(\S.*?)\s*$`)

// Cursor is the key of the option the cursor is on, "" when there is none.
func Cursor(screen string) string {
	m := cursorRow.FindAllStringSubmatch(screen, -1)
	if m == nil {
		return ""
	}
	return m[len(m)-1][1]
}

// CanAmend reports whether the prompt on screen takes a note now.
func CanAmend(screen string) bool {
	return strings.Contains(strings.ToLower(tail(screen, 4)), amendHint)
}

// NoteBox reports whether the note field of option key is open, and what it
// holds: "" while it is empty, else the note's first screen line.
func NoteBox(screen, key string) (text string, ok bool) {
	if CanAmend(screen) {
		return "", false
	}
	m := cursorRow.FindAllStringSubmatch(screen, -1)
	if m == nil || m[len(m)-1][1] != key {
		return "", false
	}
	text, ok = strings.CutPrefix(m[len(m)-1][2], "No, ")
	if text == noteEmpty {
		text = ""
	}
	return text, ok
}

// amending reports whether someone has a permission's note field open: a digit
// would be typed into it. A prompt whose own last option reads "No, and tell
// Claude …" has the hint that Enter confirms.
func amending(screen string) bool {
	foot := strings.ToLower(tail(screen, 4))
	key := Cursor(screen)
	if key == "" || !strings.Contains(foot, "esc to cancel") || strings.Contains(foot, "enter to ") || strings.Contains(foot, "navigate") {
		return false
	}
	_, ok := NoteBox(screen, key)
	return ok
}

// tail is the last n lines of a screen that aren't blank.
func tail(screen string, n int) string {
	lines := strings.Split(screen, "\n")
	var out []string
	for i := len(lines) - 1; i >= 0 && len(out) < n; i-- {
		if strings.TrimSpace(lines[i]) != "" {
			out = append(out, lines[i])
		}
	}
	return strings.Join(out, "\n")
}
