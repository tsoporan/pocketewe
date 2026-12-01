package transcript

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestReadAsk(t *testing.T) {
	for _, tc := range []struct {
		name    string
		text    string
		asks    bool
		options []string
	}{
		{"plain report", "The tests pass and the branch is pushed.\n\nNothing else is open.", false, nil},
		{"answers echoed back", "Here are your answers:\n\n1. Should it accept strings? **No**\n2. Which runner? **pytest**\n\nNo files were changed.", false, nil},
		{"question last", "The fix is in.\n\nWant me to open the PR?", true, nil},
		{"question then a status line", "Should I merge it now?\n\nThe preview is still up.", true, nil},
		{"decision without a question mark", "Both checks are green.\n\nPR #12 needs your merge OK.", true, nil},
		{"say go", "The plan is written.\n\nSay go and I'll start the build.", true, nil},
		{"soft offer", "The page is live.\n\nI can add the credits line too.", true, nil},
		{"I can't is no offer", "The page is live.\n\nI can't reach the staging host, so it's unchecked.", false, nil},
		{"a question in code doesn't count", "Run `which node?` to check.\n\nDone.", false, nil},
		{"a question far up a long report", "Is this right?\n\n" + longPara + "\n\n" + longPara, false, nil},
		{"a code fence ends the tail", "Should I?\n\n```\nls\n```\n\nIt ran.", false, nil},
		{"inline choice", "The deploy is ready.\n\nStaging or dev first?", true, []string{"Staging", "Dev first"}},
		{"inline choice after a lead", "Want me to merge it now, or wait for CI?", true, []string{"Merge it now", "Wait for CI"}},
		{"inline choice with a question on one side", "Which do you want, or should I pick?", true, nil},
		{
			"numbered choices introduced by which",
			"Two ways to water the plants:\n\n1. **Drip line** — on a timer\n2. **By hand** — every other day\n\nWhich do you want?",
			true, []string{"Drip line", "By hand"},
		},
		{
			"lettered choices",
			"Pick one:\n(a) Keep the old name\n(b) Rename it everywhere",
			true, []string{"Keep the old name", "Rename it everywhere"},
		},
		{
			"steps before a yes/no question are not choices",
			"Next:\n1. Open the PR\n2. Merge it\n\nShould I open it now?",
			true, nil,
		},
		{
			"findings before a question are not choices",
			"- **Tests:** 40 passed\n- **Lint:** clean\n\nWant me to push?",
			true, nil,
		},
		{
			"nested details stay out of the choices",
			"Which first?\n1. **API**\n   - small\n2. **Web**",
			true, []string{"API", "Web"},
		},
		{
			"sentences are not choices",
			"Which order?\n1. " + longPara + "\n2. " + longPara,
			true, nil,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := ReadAsk(tc.text)
			if got.Asks != tc.asks || !slices.Equal(got.Options, tc.options) {
				t.Errorf("ReadAsk = %+v, want asks %v options %q", got, tc.asks, tc.options)
			}
		})
	}
}

// longPara is a made-up paragraph of about 500 characters.
const longPara = "The migration adds a column with a default, backfills it in batches of a thousand rows, " +
	"and then drops the default once every row has a value, so the table is never locked for long. " +
	"Each batch commits on its own, which means a failure halfway leaves the earlier rows done and the " +
	"rest untouched; running it again picks up where it stopped. The batch size came from the staging " +
	"copy, where a thousand rows took under a second, and the whole backfill finished in about four minutes."

// The ask's text runs from where it starts, past a status line under it,
// and takes in the list of choices it introduces.
func TestReadAskText(t *testing.T) {
	a := ReadAsk("Done.\n\nWant me to open the PR?\n\nThe preview is still up.")
	if a.Text != "Want me to open the PR?\n\nThe preview is still up." {
		t.Errorf("text %q", a.Text)
	}
	a = ReadAsk("Report.\n\nWhich one?\n\n1. **API**\n2. **Web**")
	if a.Text != "Which one?\n\n1. **API**\n2. **Web**" || len(a.Options) != 2 {
		t.Errorf("ask %+v", a)
	}
	a = ReadAsk("Report.\n\n- **Tea** — green\n- **Coffee** — black\n\nWhich do you want?")
	if a.Text != "- **Tea** — green\n- **Coffee** — black\n\nWhich do you want?" {
		t.Errorf("text %q", a.Text)
	}
}

// A cut message keeps its whole ask, not only the last paragraph.
func TestBoundMessageKeepsTheAsk(t *testing.T) {
	text := strings.Repeat("Report line.\n", 1000) + "\nWant me to merge it?\n\nCI is still running."
	a := ReadAsk(text)
	got := boundMessage(text, a.Text)
	if !strings.HasSuffix(got, "\n…\n\nWant me to merge it?\n\nCI is still running.") || utf8.RuneCountInString(got) > MaxMessage {
		t.Errorf("bounded tail %q", got[max(len(got)-80, 0):])
	}
}
