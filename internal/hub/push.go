package hub

import (
	"slices"
	"strings"
	"time"

	"github.com/tsoporan/pocketewe/internal/herdr"
	"github.com/tsoporan/pocketewe/internal/push"
	"github.com/tsoporan/pocketewe/internal/transcript"
)

// Pusher is what the hub feeds the push engine (*push.Service): the full
// agent set after every change, desk-activity times and the node key's
// expiry. Each call must return quickly; the hub holds its lock across it,
// so the engine sees changes in order.
type Pusher interface {
	Observe(agents []push.Agent)
	FocusEvent(at time.Time)
	SetExpiry(at *time.Time)
}

// PushInfo is the snapshot's push field: what the app needs to subscribe.
type PushInfo struct {
	VAPIDPublicKey string `json:"vapid_public_key"`
}

// SetPusher attaches the push engine. It hands over the key expiry at once,
// and the agent set once the hub has listed (at once if it has), so it may
// be called before or after Start and SetKeyExpiry.
func (h *Hub) SetPusher(p Pusher) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pusher = p
	p.SetExpiry(h.keyExpiry)
	h.observePushLocked()
}

// FocusEvent records desk activity the hub didn't see as a herdr event,
// such as the app's focus_on_desktop.
func (h *Hub) FocusEvent() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.focusEventLocked()
}

// focusEventLocked tells the push engine and the queue the desktop was
// just used. Callers hold h.mu.
func (h *Hub) focusEventLocked() {
	if h.pusher != nil {
		h.pusher.FocusEvent(h.now())
	}
	if h.queue != nil {
		h.queue.FocusEvent(h.now())
	}
}

// PromptSent records that the app, not someone at the computer, is sending
// paneID a prompt.
func (h *Hub) PromptSent(paneID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.promptsSent == nil {
		h.promptsSent = map[string]time.Time{}
	}
	h.promptsSent[paneID] = h.now()
}

// promptWait is how long a prompt the app sent may take to show in the
// agent's session.
const promptWait = 10 * time.Minute

// typedLocked tells the push engine someone is at the computer when snap
// has a newer prompt than r's, typed into the agent focused in herdr. One
// the app sent doesn't count. Call it before r.snap changes; callers hold
// h.mu.
func (h *Hub) typedLocked(r *record, focused bool, snap *transcript.Snapshot) {
	if r.snap == nil || snap == nil || !snap.TurnStart.After(r.snap.TurnStart) {
		return
	}
	id := r.raw.PaneID
	if sent, ok := h.promptsSent[id]; ok {
		delete(h.promptsSent, id)
		if h.now().Sub(sent) < promptWait {
			return
		}
	}
	if focused && h.pusher != nil {
		h.pusher.FocusEvent(snap.TurnStart)
	}
}

// pushName is the push title: the kind's tag and the herdr agent name,
// else the session's title (as the tab is named), else the agent kind's
// label alone. Unlike Name it never falls back to the terminal title,
// which the program in the pane sets (Claude Code puts its current task
// there).
func pushName(a herdr.Agent, snap *transcript.Snapshot) string {
	name := a.Name
	if name == "" && snap != nil {
		name = snap.Title
	}
	if name == "" {
		if a.DisplayAgent != "" {
			return a.DisplayAgent
		}
		if a.Agent != "" {
			return KindLabel(a.Agent)
		}
		return a.PaneID
	}
	if tag := KindTag(a.Agent); tag != "" {
		return tag + " " + name
	}
	return name
}

// pushSaid is a Finished push's body: the ask the last message ends with,
// else its start, as plain text; "" without a read session.
func pushSaid(snap *transcript.Snapshot) string {
	if snap == nil {
		return ""
	}
	if snap.LastAsks && snap.LastAskText != "" {
		return transcript.Summary(snap.LastAskText)
	}
	return transcript.Summary(snap.LastMessage)
}

// observeLocked sends the push engine and the queue the full agent set.
// Callers hold h.mu.
func (h *Hub) observeLocked() {
	h.observePushLocked()
	h.observeQueueLocked()
}

// observePushLocked sends the push engine the full agent set, in pane
// order, once the hub has listed. Callers hold h.mu.
func (h *Hub) observePushLocked() {
	if h.pusher == nil || !h.listed {
		return
	}
	h.pushFed = true
	agents := make([]push.Agent, 0, len(h.records))
	for _, r := range h.records {
		agents = append(agents, push.Agent{
			PaneID:    r.raw.PaneID,
			Name:      pushName(r.raw, r.snap),
			Said:      pushSaid(r.snap),
			Asks:      r.snap != nil && r.snap.LastAsks,
			Workspace: h.rawWS[r.raw.WorkspaceID].Label,
			Status:    string(r.raw.AgentStatus),
			Seq:       r.pushSeq,
			Focused:   r.raw.Focused,
			Follows:   r.follows,
		})
	}
	slices.SortFunc(agents, func(a, b push.Agent) int { return strings.Compare(a.PaneID, b.PaneID) })
	h.pusher.Observe(agents)
}
