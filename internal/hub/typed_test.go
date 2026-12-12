package hub

import (
	"testing"
	"time"

	"github.com/tsoporan/pocketewe/internal/herdr"
	"github.com/tsoporan/pocketewe/internal/push"
	"github.com/tsoporan/pocketewe/internal/transcript"
)

type deskRecorder struct{ times []time.Time }

func (d *deskRecorder) Observe([]push.Agent)    {}
func (d *deskRecorder) SetExpiry(*time.Time)    {}
func (d *deskRecorder) FocusEvent(at time.Time) { d.times = append(d.times, at) }

// A prompt typed into the focused agent means someone is at the computer.
// One from the app, one to an agent in the background, or a re-read doesn't.
func TestTypedPromptIsDeskActivity(t *testing.T) {
	at := func(m int) *transcript.Snapshot {
		return &transcript.Snapshot{TurnStart: time.Now().Add(time.Duration(m) * time.Minute)}
	}
	first := at(-9)
	for _, tc := range []struct {
		name     string
		old, now *transcript.Snapshot
		focused  bool
		fromApp  bool
		want     bool
	}{
		{"typed at the desk", first, at(0), true, false, true},
		{"sent by the app", first, at(0), true, true, false},
		{"another agent's", first, at(0), false, false, false},
		{"the same prompt again", first, first, true, false, false},
		{"its session read for the first time", nil, at(0), true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &deskRecorder{}
			h := &Hub{now: time.Now}
			h.pusher = d
			if tc.fromApp {
				h.PromptSent("p1")
			}
			h.typedLocked(&record{raw: herdr.Agent{PaneID: "p1"}, snap: tc.old}, tc.focused, tc.now)
			if got := len(d.times) == 1; got != tc.want {
				t.Errorf("desk activity %v, want %v", got, tc.want)
			}
			// Only the app's one prompt is discounted.
			h.typedLocked(&record{raw: herdr.Agent{PaneID: "p1"}, snap: tc.now}, true, at(1))
			if len(d.times) == 0 {
				t.Error("the next typed prompt didn't count")
			}
		})
	}
}
