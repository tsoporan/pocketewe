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

var codexQueuedRe = regexp.MustCompile(`^\? \d+ questions?$`)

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

// dropCodexOther leaves out Codex's "Other" row, which takes a typed
// answer, when the rows before it are the session's options.
func dropCodexOther(opts []RawOption, want []string) []RawOption {
	if len(want) == 0 || len(opts) != len(want)+1 || opts[len(want)].Label != "Other" {
		return opts
	}
	for i, l := range want {
		if opts[i].Label != l {
			return opts
		}
	}
	return opts[:len(want)]
}

// Opened reports whether screen shows q's question opened: the same prompt
// and options, each under the same key.
func Opened(screen string, q Question) bool {
	s := Parse(screen)
	if s.Kind != KindAsk || s.Prompt != q.Title || len(s.Options) < len(q.Options) {
		return false
	}
	for i, o := range q.Options {
		if s.Options[i].Key != o.Key || s.Options[i].Label != o.Label {
			return false
		}
	}
	return true
}
