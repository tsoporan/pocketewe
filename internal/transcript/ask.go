package transcript

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Ask is what the end of an agent's message asks of the person: whether it
// asks at all, the choices it offers, as written, in order, and Text, the
// message's end from where the ask starts (its list of choices included),
// so it can be shown whole.
type Ask struct {
	Asks    bool
	Options []string
	Text    string
}

const (
	// askTailParagraphs is how many of the last paragraphs may hold the
	// ask: an agent often adds a status line or two under its question.
	askTailParagraphs = 3
	// askTailRunes bounds those paragraphs, so a long report's middle
	// never counts as its ask.
	askTailRunes = 900
	// maxOptions and maxOptionRunes bound a list that passes for choices.
	maxOptions     = 6
	maxOptionRunes = 60
	// maxInlineWords bounds each side of an "A or B?" question.
	maxInlineWords = 5
)

var (
	// askPhrases are asks that often have no "?": offers, gates and
	// requests for a decision. Read in the last paragraphs only.
	askPhrases = regexp.MustCompile(`(?i)\b(?:` +
		`want me to|should i|shall i|do you want|would you like|ok to proceed|okay to proceed|let me know|` +
		`(?:pick|choose) (?:one|between)|` +
		`your (?:call|ok|okay|go-ahead|answer|decision|sign-?off)|go-ahead|` +
		`needs? your (?:\w+ )?(?:ok|okay|approval|call|decision|input|sign-?off|answer|go-ahead)|` +
		`(?:still )?wait(?:s|ing)? (?:on|for) you|still (?:for|on) you|still need your|` +
		`say ["“'‘]|say (?:go|the word|yes|ship it|if you want|so)|tell me (?:to|what|which|if|whether|when)|` +
		`once you(?:'ve| have)? (?:answer|decide|confirm|approve)|when you're happy|unless you want|` +
		`if (?:that|this|it)(?:'s| is| looks) right|if you want,? i(?:'ll| can| will)|` +
		`i can (?:also )?(?:\S+ ){0,12}?(?:next|now|later|first|if you (?:want|like|'d like))` +
		`)\b`)
	// choiceCue marks the line that introduces or follows a list of choices.
	// A yes/no question such as "Should I open both PRs?" is no cue: a list
	// above it is what it will do, not a choice.
	choiceCue = regexp.MustCompile(`(?i)\b(?:options?|choose|choice|which|either|pick|prefer|or)\b`)
	// offer is a sentence that starts "I can …": an agent's offer of a next
	// step, with or without "if you want".
	offer = regexp.MustCompile(`(?:^|[.!?]\s+|\n)I can (?:also )?[a-z]`)
	// questionWord starts a side of "A or B" that is the question itself,
	// not a choice ("Which do you want, or …").
	questionWord = regexp.MustCompile(`(?i)^(?:is|are|which|what|how|would|could|can|should|shall|will)\b`)
	// listItem is a top-level list item; nested ones are details.
	listItem    = regexp.MustCompile(`^ ?(?:(\d{1,2})[.)]|\(?([a-eA-E])[.)]|[-*•])\s+(\S.*)$`)
	boldLabel   = regexp.MustCompile(`^\*\*(.+?)\*\*`)
	askLead     = regexp.MustCompile(`(?i)^(?:so,?\s+|and\s+)?(?:do you want me to|want me to|should i|shall i|should we|shall we|do you want(?: to)?|would you like(?: me)? to|would you rather|you'd rather|rather|is it)\s+`)
	labelBreaks = []string{" — ", " – ", " - ", ": ", ". "}
)

// ReadAsk reads what a message's end asks. It asks when one of its last
// paragraphs has a sentence ending in "?" (outside code) or an ask phrase
// such as "Want me to", "Let me know" or "needs your OK". Its options are
// the two sides of an "A or B?" question, else a short numbered, lettered
// or bulleted list among those paragraphs that the ask introduces.
func ReadAsk(text string) Ask {
	tail := askTail(text)
	from := -1
	for i, p := range tail {
		if c := stripCode(p); endsInQuestion(p) || askPhrases.MatchString(c) || offer.MatchString(c) {
			from = i
			break
		}
	}
	if from < 0 {
		return Ask{}
	}
	// The question's own "A or B?" beats a list above it: the list is often
	// the steps or findings the choice is about.
	a := Ask{Asks: true, Options: inlineOptions(tail)}
	if a.Options == nil {
		var at int
		if a.Options, at = listOptions(tail); a.Options != nil {
			from = min(from, at)
		}
	}
	a.Text = strings.Join(tail[from:], "\n\n")
	return a
}

// askTail is the message's last paragraphs, up to askTailParagraphs and
// askTailRunes, oldest first. A code fence ends the search: what's above
// it is the report, not the ask.
func askTail(text string) []string {
	var paras []string
	for _, p := range strings.Split(strings.TrimSpace(text), "\n\n") {
		if p = strings.TrimSpace(p); p != "" {
			paras = append(paras, p)
		}
	}
	var tail []string
	n := 0
	for i := len(paras) - 1; i >= 0 && len(tail) < askTailParagraphs; i-- {
		p := paras[i]
		if strings.Contains(p, "```") {
			break
		}
		n += utf8.RuneCountInString(p)
		if n > askTailRunes && len(tail) > 0 {
			break
		}
		tail = append([]string{p}, tail...)
	}
	return tail
}

// endsInQuestion reports whether any line of a paragraph, outside code,
// ends in a question (see Asks).
func endsInQuestion(p string) bool {
	for _, l := range strings.Split(stripCode(p), "\n") {
		if Asks(l) {
			return true
		}
	}
	return false
}

// stripCode drops `code spans`, so a "?" or phrase inside code doesn't count.
func stripCode(s string) string {
	var b strings.Builder
	in := false
	for _, r := range s {
		if r == '`' {
			in = !in
			continue
		}
		if !in {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// listOptions is a run of 2 to maxOptions list items in the tail that the
// ask introduces or follows: the line just before it, or just after it,
// ends in "?" or ":" and names a choice ("which", "or", "options", "should
// I", …). A list of findings above a question isn't offered as choices.
func listOptions(tail []string) (options []string, para int) {
	var lines []string
	var paraOf []int // the tail paragraph of each line
	for i, p := range tail {
		for _, l := range strings.Split(p, "\n") {
			lines, paraOf = append(lines, l), append(paraOf, i)
		}
		lines, paraOf = append(lines, ""), append(paraOf, i)
	}
	cue := func(l string) bool {
		l = strings.TrimSpace(stripCode(l))
		return (strings.HasSuffix(l, ":") || Asks(l)) && choiceCue.MatchString(l)
	}
	var best []string
	for i := 0; i < len(lines); {
		if listItem.FindStringSubmatch(lines[i]) == nil {
			i++
			continue
		}
		var run []string
		j := i
		for ; j < len(lines); j++ {
			if strings.HasPrefix(lines[j], "  ") && strings.TrimSpace(lines[j]) != "" {
				continue // a nested item or a wrapped line: part of the one above
			}
			m := listItem.FindStringSubmatch(lines[j])
			if m == nil {
				break
			}
			run = append(run, optionLabel(m[3]))
		}
		if len(run) >= 2 && len(run) <= maxOptions {
			if b := neighbourAt(lines, i, -1); b >= 0 && cue(lines[b]) {
				best, para = run, paraOf[b]
			} else if a := neighbourAt(lines, j-1, +1); a >= 0 && cue(lines[a]) {
				best, para = run, paraOf[i]
			}
		}
		i = j
	}
	// A label cut short (see trimLabel) was a sentence, not a choice.
	for _, o := range best {
		if o == "" || strings.HasSuffix(o, "…") {
			return nil, 0
		}
	}
	return best, para
}

// neighbourAt is the index of the nearest non-blank line before (dir -1)
// or after (+1) line i, or -1.
func neighbourAt(lines []string, i, dir int) int {
	for j := i + dir; j >= 0 && j < len(lines); j += dir {
		if strings.TrimSpace(lines[j]) != "" {
			return j
		}
	}
	return -1
}

// optionLabel shortens a list item to its label: a **bold** lead, else the
// text before a dash, colon or full stop, at most maxOptionRunes.
func optionLabel(item string) string {
	item = strings.TrimSpace(item)
	if m := boldLabel.FindStringSubmatch(item); m != nil {
		return trimLabel(m[1])
	}
	for _, sep := range labelBreaks {
		if i := strings.Index(item, sep); i > 0 {
			item = item[:i]
		}
	}
	return trimLabel(strings.NewReplacer("**", "", "__", "", "`", "").Replace(item))
}

func trimLabel(s string) string {
	s = strings.TrimRight(strings.TrimSpace(s), ".:;,?")
	r := []rune(s)
	if len(r) <= maxOptionRunes {
		return s
	}
	cut := string(r[:maxOptionRunes-1])
	if i := strings.LastIndexByte(cut, ' '); i > 0 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,") + "…"
}

// inlineOptions reads "A or B?" from the tail's last question: the words
// around a single " or ", each side at most maxInlineWords, after any lead
// such as "Want me to" or a comma.
func inlineOptions(tail []string) []string {
	var q string
	for i := len(tail) - 1; i >= 0 && q == ""; i-- {
		lines := strings.Split(stripCode(tail[i]), "\n")
		for j := len(lines) - 1; j >= 0; j-- {
			if Asks(lines[j]) {
				q = lastSentence(lines[j])
				break
			}
		}
	}
	q = strings.TrimRightFunc(strings.NewReplacer("**", "", "__", "").Replace(q), func(r rune) bool {
		return r == '?' || unicode.IsSpace(r)
	})
	if strings.Count(q, " or ") != 1 {
		return nil
	}
	left, right, _ := strings.Cut(q, " or ")
	left = strings.TrimRight(left, " ,")
	if i := strings.LastIndexAny(left, ",:;—"); i >= 0 {
		left = left[i+1:]
	}
	left = askLead.ReplaceAllString(strings.TrimSpace(left), "")
	right = askLead.ReplaceAllString(strings.TrimSpace(right), "")
	for _, side := range []string{left, right} {
		if side == "" || len(strings.Fields(side)) > maxInlineWords || questionWord.MatchString(side) {
			return nil
		}
	}
	return []string{capitalize(left), capitalize(right)}
}

// lastSentence is the last sentence of a line that ends in "?".
func lastSentence(l string) string {
	l = strings.TrimSpace(l)
	body := strings.TrimRight(l, "?")
	if i := strings.LastIndexAny(body, ".!?"); i >= 0 && i+1 < len(l) {
		return strings.TrimSpace(l[i+1:])
	}
	return l
}

func capitalize(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[n:]
}
