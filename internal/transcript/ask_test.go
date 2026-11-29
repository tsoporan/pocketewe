package transcript

import (
	"slices"
	"testing"
)

func TestReadAsk(t *testing.T) {
	for _, tc := range []struct {
		name    string
		text    string
		asks    bool
		options []string
	}{
		{"plain report", "The tests pass and the branch is pushed.\n\nNothing else is open.", false, nil},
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
