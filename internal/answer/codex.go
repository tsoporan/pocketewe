package answer

// Codex CLI 0.172, read in an isolated herdr session on 2026-11-30. A
// question (its request_user_input tool) doesn't stop the turn: it is
// queued under the work as
//
//	• Queued follow-up inputs
//	  ? 1 question
//	    shift+← to answer
//
// which herdr reports as blocked. shift+left opens it: the question, then
// "› 1. Yes", "2. No", "3. Other" and an "enter submit   ^] skip   shift+→
// main prompt" footer. There a digit answers at once. Sent in the same
// send_keys call as shift+left, the digit is lost, so it goes only once the
// dialog shows (Opened). The queued lines don't say the options; the
// session does.

import (
	"regexp"
	"strconv"
	"strings"
)

const codexOpenKey = "shift+left"

// agyCounter is the "Question 1/2: " agy's ask_question puts before each
// question (agy 1.5.20, 2026-11-30): a digit answers it and moves to the
// next; the last one's digit submits them all.
var agyCounter = regexp.MustCompile(`^Question \d+/\d+: `)

// codexQueuedRe matches "? 1 question", and "? 1 question · 15s" once it
// has waited a few seconds.
var codexQueuedRe = regexp.MustCompile(`^\? \d+ questions?( · \S+)?$`)

// codexQueued reports whether the screen shows Codex's queued question.
func codexQueued(screen string) bool {
	lines := strings.Split(screen, "\n")
	for i, l := range lines {
		if !codexQueuedRe.MatchString(strings.TrimSpace(l)) {
			continue
		}
		for _, next := range lines[i+1:] {
			if t := strings.TrimSpace(next); t != "" {
				if t == "shift+← to answer" {
					return true
				}
				break
			}
		}
	}
	return false
}

// codexDialog reports whether the screen shows Codex's open question
// dialog, by its footer.
func codexDialog(screen string) bool {
	for _, l := range strings.Split(screen, "\n") {
		if t := strings.TrimSpace(l); strings.HasPrefix(t, "enter submit") && strings.HasSuffix(t, "shift+→ main prompt") {
			return true
		}
	}
	return false
}

// codexAsk is the question the session says is queued, as the open dialog
// numbers it.
func codexAsk(p Pending) (Screen, bool) {
	if p.Question == "" || len(p.Options) == 0 || len(p.Options) > 8 {
		return Screen{}, false
	}
	s := Screen{Kind: KindAsk, Prompt: p.Question}
	for i, l := range p.Options {
		s.Options = append(s.Options, RawOption{Key: strconv.Itoa(i + 1), Label: l})
	}
	return s, true
}

// fold is text as compared across a screen's line breaks: single spaces,
// no trailing "…".
func fold(s string) string {
	return strings.Join(strings.Fields(strings.TrimSuffix(strings.TrimSpace(s), "…")), " ")
}

// codexMatch reports whether a parsed screen shows Codex's open dialog for
// the session's question p. The screen keeps only the question's last
// line as the prompt, and wraps or cuts long options, so the prompt must
// end the question and each option (its label and wrapped lines) start
// the session's option under the same key. Only Codex's "Other" may follow.
func codexMatch(s Screen, p Pending) bool {
	if s.Kind != KindAsk || p.Question == "" || len(p.Options) == 0 || len(s.Options) < len(p.Options) {
		return false
	}
	if pr := fold(s.Prompt); pr == "" || !strings.HasSuffix(fold(p.Question), pr) {
		return false
	}
	for i, want := range p.Options {
		o := s.Options[i]
		got := fold(o.Label + " " + strings.Join(o.Detail, " "))
		if o.Key != strconv.Itoa(i+1) || got == "" || !strings.HasPrefix(fold(want), got) {
			return false
		}
	}
	extra := s.Options[len(p.Options):]
	return len(extra) == 0 || (len(extra) == 1 && extra[0].Label == "Other")
}

// Opened reports whether screen shows q, a queued Codex question (Open),
// opened: its question and options, each under the same key.
func Opened(screen string, q Question) bool {
	p := Pending{Question: q.Title}
	for _, o := range q.Options {
		p.Options = append(p.Options, o.Label)
	}
	return codexMatch(Parse(screen), p)
}
