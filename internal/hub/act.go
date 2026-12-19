package hub

import (
	"context"
	"time"

	"github.com/tsoporan/pocketewe/internal/answer"
	"github.com/tsoporan/pocketewe/internal/herdr"
)

// What the server needs to act on an agent safely. The hub never sends
// input itself.

// Has reports whether paneID is a known agent pane. The server sends input
// only to these, never to a herdr agent name.
func (h *Hub) Has(paneID string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.records[paneID] != nil
}

// HasWorkspace reports whether the hub lists the workspace.
func (h *Hub) HasWorkspace(workspaceID string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, ok := h.rawWS[workspaceID]
	return ok
}

// Blocked reports whether the hub sees the pane's agent as blocked.
func (h *Hub) Blocked(paneID string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	r := h.records[paneID]
	return r != nil && r.raw.AgentStatus == herdr.StatusBlocked
}

// Question re-reads a blocked agent's screen now and returns its question,
// built exactly as the detail builds it. An idle or done agent whose screen
// still shows a dialog (see answer.DialogOpen) has one too. It returns nil
// when the agent has none, and ErrNotFound for an unknown pane.
func (h *Hub) Question(ctx context.Context, paneID string) (*answer.Question, error) {
	q, _, err := h.readQuestion(ctx, paneID)
	return q, err
}

// StillAsks re-reads the pane's screen and reports whether q, as Question
// returned it, is still up there. It errs on true when the agent changed
// during the read, so the caller looks again.
func (h *Hub) StillAsks(ctx context.Context, paneID string, q *answer.Question) (bool, error) {
	now, moved, err := h.readQuestion(ctx, paneID)
	if err != nil || moved {
		return true, err
	}
	return now != nil && now.Exact == q.Exact && now.Seen.Equal(q.Seen), nil
}

// sighting is a prompt on a pane's screen and when the hub first saw it.
type sighting struct {
	prompt string
	at     time.Time
}

// sightLocked sets q.Seen. The same prompt after a status change is a new one.
// Callers hold h.mu.
func (h *Hub) sightLocked(r *record, q *answer.Question) {
	id := r.raw.PaneID
	s, ok := h.sighted[id]
	if !ok || s.prompt != q.Exact || r.seenChange && s.at.Before(r.changedAt) {
		s = sighting{prompt: q.Exact, at: h.now()}
	}
	h.sighted[id] = s
	q.Seen = s.at
}

// readQuestion is Question; moved is set when the agent changed during the
// read, so there is no telling.
func (h *Hub) readQuestion(ctx context.Context, paneID string) (q *answer.Question, moved bool, err error) {
	h.mu.Lock()
	r := h.records[paneID]
	if r == nil {
		h.mu.Unlock()
		return nil, false, ErrNotFound
	}
	a, epoch, holds, looks := r.raw, r.epoch, r.holds, h.looksLocked(r)
	h.mu.Unlock()
	switch a.AgentStatus {
	case herdr.StatusBlocked, herdr.StatusIdle, herdr.StatusDone:
	default:
		if !looks {
			return nil, false, nil
		}
	}
	snap := h.readTranscript(a)
	res, err := h.client.Read(ctx, paneID, herdr.SourceVisible, 0)
	if err != nil {
		return nil, false, err
	}
	h.mu.Lock()
	if h.records[paneID] != r || r.epoch != epoch {
		h.mu.Unlock()
		return nil, true, nil
	}
	over := h.settleLocked(r, res.Text, holds)
	moved = over && looks && r.raw.AgentStatus == herdr.StatusBlocked
	h.mu.Unlock()
	if over {
		return nil, moved, nil
	}
	if a.AgentStatus != herdr.StatusBlocked && !answer.DialogOpen(res.Text) {
		return nil, false, nil
	}
	got := h.question(a, epoch, res.Text, snap)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.records[paneID] != r || r.epoch != epoch {
		return nil, true, nil
	}
	if h.askedLocked(r, got) {
		h.publish()
	}
	return got.q, false, nil
}

// claimFor is how long an answered question stays claimed. Right after the
// digit is sent the hub may still see the agent blocked on the same screen;
// once the screen has had time to change, the same id on screen is a new,
// identical prompt the hub saw no status change for.
const claimFor = 5 * time.Second

type claim struct {
	questionID string
	at         time.Time
}

// ClaimAnswer records that question id of the pane is being answered. It
// reports false if it already was within claimFor, so a second tap must not
// answer whatever comes next.
func (h *Hub) ClaimAnswer(paneID, questionID string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.now()
	if c, ok := h.answered[paneID]; ok && c.questionID == questionID && now.Sub(c.at) < claimFor {
		return false
	}
	h.answered[paneID] = claim{questionID: questionID, at: now}
	return true
}

// ReleaseAnswer undoes ClaimAnswer after herdr refused the digit, so the
// question can be answered again.
func (h *Hub) ReleaseAnswer(paneID, questionID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.answered[paneID].questionID == questionID {
		delete(h.answered, paneID)
	}
}

// WaitStatus waits until done accepts the pane's status, or ctx ends. It
// returns the last status seen.
func (h *Hub) WaitStatus(ctx context.Context, paneID string, done func(herdr.Status) bool) (herdr.Status, error) {
	for {
		h.mu.Lock()
		r := h.records[paneID]
		if r == nil {
			h.mu.Unlock()
			return "", ErrNotFound
		}
		status, changed := r.raw.AgentStatus, h.changed
		h.mu.Unlock()
		if done(status) {
			return status, nil
		}
		select {
		case <-ctx.Done():
			return status, ctx.Err()
		case <-changed:
		}
	}
}
