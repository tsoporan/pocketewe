package hub

import (
	"slices"
	"time"

	"github.com/tsoporan/pocketewe/internal/answer"
	"github.com/tsoporan/pocketewe/internal/harness"
	"github.com/tsoporan/pocketewe/internal/herdr"
)

// herdr reads an agent's status off its screen and can be wrong. A Claude Code
// session with a name counts as working while a subagent's prompt is up, once
// the line above it says "Waiting for 2 background agents to finish" (Claude
// Code 2.1.351, herdr 0.9.5). So where a prompt may be up, the screen decides.
// A pane that shows one is blocked for everything in the hub
// (record.raw.AgentStatus), whatever herdr says (record.said).

const (
	// lookFor is how long a working pane's screen is read for a prompt after
	// its agent's hook reported an ask, or after one left the screen.
	lookFor = 30 * time.Second
	// goneFor is how long no prompt must show before the pane counts as
	// working again while more asks are queued: there can be a moment between
	// one prompt and the next.
	goneFor = 700 * time.Millisecond
)

// held reports whether r is blocked against herdr's word.
func (r *record) held() bool {
	return r.raw.AgentStatus == herdr.StatusBlocked && r.said == herdr.StatusWorking
}

// looksLocked reports whether r's screen is read for a prompt though its agent
// works. Callers hold h.mu.
func (h *Hub) looksLocked(r *record) bool {
	return r.raw.AgentStatus == herdr.StatusWorking && h.adapters[r.raw.Agent] != nil && h.now().Before(r.lookUntil)
}

// heardLocked takes herdr's word that r's agent is in status s, and reports
// whether that changed the status. Working doesn't end a prompt that was up:
// the next read of the screen does (settleLocked). Blocked again before that
// read is another prompt, for all the hub can tell. Callers hold h.mu.
func (h *Hub) heardLocked(r *record, s herdr.Status) bool {
	r.said = s
	if r.raw.AgentStatus == s && (s != herdr.StatusBlocked || r.sure == r.holds) {
		return false
	}
	if r.held() && r.front != "" && h.adapters[r.raw.Agent] != nil {
		r.holds++
		h.readSoonLocked(r.raw.PaneID)
		return false
	}
	r.raw.AgentStatus = s
	h.statusChangedLocked(r)
	return true
}

// settleLocked lets r's screen, just read, say whether a prompt is up where
// herdr's word isn't enough. It reports whether that is all the read is good
// for: there is no prompt, or the pane only now counts as blocked and is read
// again. holds is r.holds from before the read. Callers hold h.mu.
func (h *Hub) settleLocked(r *record, screen string, holds uint64) bool {
	switch {
	case r.raw.AgentStatus == herdr.StatusWorking:
		if h.looksLocked(r) && answer.DialogOpen(screen) && answer.Parse(screen).Kind != answer.KindUnknown {
			h.turnLocked(r, herdr.StatusBlocked)
		}
		return true
	case !r.held():
		return false
	case answer.DialogOpen(screen):
		r.goneAt, r.sure = time.Time{}, holds
		return false
	}
	now := h.now()
	if r.goneAt.IsZero() {
		r.goneAt = now
	}
	if h.queuedLocked(r) && now.Sub(r.goneAt) < goneFor {
		return true
	}
	r.lookUntil = now.Add(lookFor)
	h.turnLocked(r, r.said)
	return true
}

// settled is settleLocked for a screen read at epoch.
func (h *Hub) settled(r *record, epoch, holds uint64, screen string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.records[r.raw.PaneID] == r && r.epoch == epoch && h.settleLocked(r, screen, holds)
}

// queuedLocked reports whether asks wait behind the one last on r's screen.
// Callers hold h.mu.
func (h *Hub) queuedLocked(r *record) bool {
	return slices.ContainsFunc(h.asks[r.raw.PaneID], func(a harness.Ask) bool { return r.ask == nil || !sameAsk(a, *r.ask) })
}

func sameAsk(a, b harness.Ask) bool {
	return a.Agent == b.Agent && a.At.Equal(b.At) && a.Tool == b.Tool
}

// turnLocked gives r the status its screen shows. Callers hold h.mu.
func (h *Hub) turnLocked(r *record, s herdr.Status) {
	r.raw.AgentStatus = s
	h.statusChangedLocked(r)
	h.showStatusLocked(r)
}

// showStatusLocked publishes r's new status. Callers hold h.mu.
func (h *Hub) showStatusLocked(r *record) {
	r.line = Line(r.raw, r.snap, h.now())
	h.publish()
	// The transcript was likely written just before the change.
	select {
	case h.kick <- struct{}{}:
	default:
	}
}

// readSoonLocked has the pane's screen read now. Callers hold h.mu.
func (h *Hub) readSoonLocked(paneID string) {
	if pw := h.watched[paneID]; pw != nil {
		pw.screen = nil // read before this
		pw.wakeDetail()
		return
	}
	h.kickAsks()
}
