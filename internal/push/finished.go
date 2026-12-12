package push

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Finished agents share one notification per device, under one tag. It
// names every agent that finished and hasn't been looked at since, those
// that ask something first, and buzzes at most once every Config.BuzzEvery,
// or Config.AskEvery for one that asks: an agent that finishes in between is
// added without a sound, and buzzes when that time is up if it's still
// unread. Both times run from the last buzz, whatever it was for. An agent
// leaves it once it is no longer done (herdr says so when its pane is looked
// at, or it works again) or is opened in the app; the last one out clears it.

const (
	tagFinished      = "finished"
	defaultBuzzEvery = 15 * time.Minute
	defaultAskEvery  = 5 * time.Minute
	// maxListed agents get a line of at most maxLine runes, so the body
	// fits in maxBody.
	maxListed = 4
	maxLine   = 45
)

// finished is one subscription's Finished notification.
type finished struct {
	members  map[string]uint64 // pane id -> the seq it finished with
	quiet    map[string]bool   // members added without a buzz since the last one
	added    bool              // a member was added in this step
	shown    bool              // it went out and is believed shown
	lastBuzz time.Time
}

// finishedLocked returns the subscription's, making it on first use.
func (s *Service) finishedLocked(sub string) *finished {
	f := s.finished[sub]
	if f == nil {
		f = &finished{members: map[string]uint64{}, quiet: map[string]bool{}}
		s.finished[sub] = f
	}
	return f
}

func (f *finished) add(a Agent) {
	f.members[a.PaneID], f.quiet[a.PaneID], f.added = a.Seq, true, true
}

func (f *finished) drop(paneID string) {
	delete(f.members, paneID)
	delete(f.quiet, paneID)
}

// finishedJobsLocked returns the Finished pushes due now, after this step's
// members were added: a new list, a late buzz, or a clear. soonest gets the
// time of the next late buzz.
func (s *Service) finishedJobsLocked(now time.Time, soonest func(time.Time)) []job {
	var jobs []job
	for id, f := range s.finished {
		r := s.subs[id]
		if r == nil {
			delete(s.finished, id)
			continue
		}
		var agents []Agent
		for pane, seq := range f.members {
			p := s.panes[pane]
			if p == nil || p.agent.Status != statusDone || p.agent.Seq != seq {
				f.drop(pane)
				continue
			}
			agents = append(agents, p.agent)
		}
		added := f.added
		f.added = false
		if len(agents) == 0 {
			if f.shown {
				f.shown = false
				jobs = append(jobs, job{subID: r.ID, endpoint: r.Endpoint, keys: r.Keys, msg: message{Kind: kindClear, Tag: tagFinished, URL: "/"}})
			}
			continue
		}
		every := s.cfg.BuzzEvery
		if slices.ContainsFunc(agents, func(a Agent) bool { return a.Asks && f.quiet[a.PaneID] }) {
			every = min(every, s.cfg.AskEvery)
		}
		next := f.lastBuzz.Add(every)
		buzz := !now.Before(next)
		if !added && len(f.quiet) == 0 {
			continue
		}
		if !added {
			// Only the late buzz is left, and it waits as a new alert would.
			if until := s.holdLocked(r, &slot{}, Agent{Status: statusDone}, now); !until.IsZero() {
				soonest(until)
				continue
			}
			if !buzz {
				soonest(next)
				continue
			}
		}
		if buzz {
			f.lastBuzz = now
			clear(f.quiet)
		} else {
			soonest(next)
		}
		slices.SortFunc(agents, func(a, b Agent) int {
			if a.Asks != b.Asks {
				if a.Asks {
					return -1
				}
				return 1
			}
			return cmp.Or(s.panes[b.PaneID].since.Compare(s.panes[a.PaneID].since), cmp.Compare(a.PaneID, b.PaneID))
		})
		f.shown = true
		m := finishedMessage(agents, s.canView(r.who()))
		m.Silent = !buzz
		jobs = append(jobs, job{subID: r.ID, endpoint: r.Endpoint, keys: r.Keys, msg: m, who: r.who()})
	}
	return jobs
}

// finishedMessage names the agents that finished, in order. show lets it
// carry what they said (Service.canView).
func finishedMessage(agents []Agent, show bool) message {
	if len(agents) == 1 {
		a := agents[0]
		m := message{Kind: kindDone, Tag: tagFinished, Title: agentTitle(a), Body: withWorkspace("Finished", a.Workspace), URL: agentURL(a.PaneID)}
		if show && a.Said != "" {
			m.Body = a.Said
		}
		return m
	}
	asks := 0
	var lines []string
	for i, a := range agents {
		if a.Asks {
			asks++
		}
		if i >= maxListed {
			continue
		}
		line := agentTitle(a)
		if show && a.Asks && a.Said != "" {
			line += ": " + strings.Join(strings.Fields(a.Said), " ")
		}
		lines = append(lines, clip(line, maxLine))
	}
	if more := len(agents) - len(lines); more > 0 {
		lines = append(lines, fmt.Sprintf("and %d more", more))
	}
	title := fmt.Sprintf("%d agents finished", len(agents))
	switch {
	case asks == 1:
		title += ", 1 asks you something"
	case asks > 1:
		title += fmt.Sprintf(", %d ask you something", asks)
	}
	return message{Kind: kindDone, Tag: tagFinished, Title: title, Body: strings.Join(lines, "\n"), URL: "/"}
}
