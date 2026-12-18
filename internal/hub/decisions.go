package hub

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/tsoporan/pocketewe/internal/answer"
	"github.com/tsoporan/pocketewe/internal/harness"
	"github.com/tsoporan/pocketewe/internal/herdr"
)

// Decision is one thing a blocked pane waits on you for. A pane can hold
// several, as when subagents ask at once: the one on screen can be answered,
// the others are known from the agent's hook and wait behind it.
type Decision struct {
	// ID is the question's when it is on screen.
	ID       string `json:"id"`
	OnScreen bool   `json:"on_screen"`
	Title    string `json:"title"`
	// Command is what it wants to run, shortened; Title is then empty.
	Command string `json:"command,omitempty"`
	// Who is the subagent that asks, "" for the main agent or when there is
	// nothing to say.
	Who   string    `json:"who,omitempty"`
	Group string    `json:"group,omitempty"`
	Phase string    `json:"phase,omitempty"`
	At    time.Time `json:"at"`
	// More is how many wait behind the one on screen without a row of their
	// own: no hook reported them.
	More int `json:"more,omitempty"`
}

// askRead is what one read of a pane's prompt gives.
type askRead struct {
	q      *answer.Question
	ask    *harness.Ask // the hook's report of it, when there is just one
	queued []Decision
}

// maxDecisionText bounds a decision's command or title, in characters.
const maxDecisionText = 160

// onScreen is the decision of the question on screen.
func onScreen(q *answer.Question, queued int) Decision {
	d := Decision{ID: q.ID, OnScreen: true, At: q.Seen.UTC().Truncate(time.Millisecond)}
	switch {
	case q.Kind == answer.KindUnknown:
		d.Title = "Waiting for you" // its title is whatever the screen had there
	case q.Command != nil:
		d.Command = clipText(*q.Command)
	case q.Title == answer.TitleChange:
		d.Title = "Change " + q.Where + "?"
	default:
		d.Title = clipText(q.Title)
	}
	if a := q.Asker; a != nil {
		d.Who = a.Who()
		d.More = max(a.More-queued, 0)
		if a.Group != nil {
			d.Group, d.Phase = a.Group.Name, a.Group.Phase
		}
	}
	return d
}

// queuedBehind are the decisions of the asks reported but not on screen.
func queuedBehind(asks []harness.Ask, who harness.Asker, sess *harness.Session) []Decision {
	var out []Decision
	for _, ask := range asks {
		if slices.ContainsFunc(who.Asks, func(a *harness.Ask) bool { return a.Agent == ask.Agent && a.At.Equal(ask.At) && ask.Tool == a.Tool }) {
			continue // on screen, or one of those that could be
		}
		sum := sha256.Sum256([]byte(ask.Session + "\x00" + ask.Agent + "\x00" + ask.Tool + "\x00" + ask.At.String()))
		d := Decision{ID: hex.EncodeToString(sum[:12]), At: ask.At.UTC().Truncate(time.Millisecond)}
		file := path.Base(ask.Subject)
		switch {
		case ask.Subject == "":
			d.Title = "Use " + ask.Tool + "?"
		case ask.Kind == harness.Execute:
			d.Command = clipText(ask.Subject)
		case ask.Kind == harness.Edit:
			d.Title = "Change " + file + "?"
		case ask.Kind == harness.Read:
			d.Title = "Read " + file + "?"
		case ask.Kind == harness.Fetch:
			d.Title = clipText("Open " + ask.Subject + "?")
		default:
			d.Title = clipText(ask.Subject)
		}
		for _, a := range sess.Agents {
			if a.ID != ask.Agent || a.ID == "" {
				continue
			}
			d.Who, d.Phase = agentName(a), answer.PlainName(a.Phase)
			for _, g := range sess.Groups {
				if g.ID == a.Group {
					d.Group = answer.PlainName(g.Name)
				}
			}
		}
		if d.Who == "" && ask.Agent != "" {
			d.Who = answer.PlainName(ask.Type) + " agent" // its records aren't there yet
		}
		out = append(out, d)
	}
	return out
}

func clipText(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > maxDecisionText {
		return string(r[:maxDecisionText-1]) + "…"
	}
	return s
}

// askedLocked records what a read of r's prompt gave, and reports whether its
// decisions changed. got.q is nil when no prompt is up. Callers hold h.mu and
// publish the change.
func (h *Hub) askedLocked(r *record, got askRead) bool {
	var now []Decision
	if got.q != nil {
		h.sightLocked(r, got.q)
		if got.ask != nil {
			r.ask, r.askPrompt = got.ask, got.q.Prompt
		}
		if r.raw.AgentStatus == herdr.StatusBlocked {
			h.frontLocked(r, got.q)
			now = append([]Decision{onScreen(got.q, len(got.queued))}, got.queued...)
		}
	}
	if slices.Equal(now, r.decisions) {
		return false
	}
	r.decisions = now
	return true
}

// frontLocked notices that another decision took the place of the one on
// screen, with the pane blocked all along: herdr reports no change then, and
// the push engine must hear of it. The steps of one question are one decision,
// and a screen that can't be read for a moment is none. Callers hold h.mu.
func (h *Hub) frontLocked(r *record, q *answer.Question) {
	if q.Kind == answer.KindUnknown {
		return
	}
	front := q.Prompt
	if len(q.Steps) > 0 {
		b, _ := json.Marshal(stepHeaders(q.Steps))
		front = string(b)
	}
	if r.front != "" && r.front != front {
		h.epoch++
		r.pushSeq, r.follows = h.epoch, true
	}
	r.front = front
}

func stepHeaders(steps []answer.Step) []string {
	out := make([]string, len(steps))
	for i, s := range steps {
		out[i] = s.Header
	}
	return out
}

// askEvery is how often the prompt of a blocked pane nobody watches is read: a
// watched one is read by its own poller.
const askEvery = time.Second

// askWait bounds one such read.
const askWait = 2 * time.Second

// askLoop keeps the decisions of blocked panes current.
func (h *Hub) askLoop(ctx context.Context) {
	t := time.NewTicker(askEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-h.askKick:
		}
		for _, pane := range h.blockedUnwatched() {
			rctx, cancel := context.WithTimeout(ctx, askWait)
			// A failed read keeps the last decisions; a lost herdr is logged
			// where its connection is kept.
			_, _, _ = h.readQuestion(rctx, pane)
			cancel()
		}
	}
}

func (h *Hub) kickAsks() {
	select {
	case h.askKick <- struct{}{}:
	default:
	}
}

func (h *Hub) blockedUnwatched() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []string
	for id, r := range h.records {
		if r.raw.AgentStatus == herdr.StatusBlocked && h.watched[id] == nil {
			out = append(out, id)
		}
	}
	return out
}
