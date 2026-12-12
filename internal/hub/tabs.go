package hub

import (
	"slices"
	"strings"
)

// TabTitle is what a tab's agent is called: herdr's name for it and the
// title of its session.
type TabTitle struct {
	TabID     string
	AgentName string // herdr's agent name, "" when unnamed
	Kind      string // herdr's agent kind, such as "claude"
	Title     string
}

// codexTitle is the thread's name in the terminal title Codex sets: "<thread
// name> | <dir>", with "[ ! ] Action Required | " in front while it waits on
// the person. A title without a name is returned as it is.
func codexTitle(title string) string {
	if parts := strings.Split(title, " | "); len(parts) >= 2 {
		return strings.TrimSpace(parts[len(parts)-2])
	}
	return title
}

// TabTitles is one title per tab that has an agent with one: the session's
// title (Claude Code, agy), else the terminal title Claude Code or Codex
// sets (a session title, plus " | <repo>" for Codex, which is cut). A tab
// with several agents takes its first pane's.
func (h *Hub) TabTitles() []TabTitle {
	h.mu.Lock()
	defer h.mu.Unlock()
	panes := make([]string, 0, len(h.records))
	for id := range h.records {
		panes = append(panes, id)
	}
	slices.Sort(panes)
	var out []TabTitle
	seen := map[string]bool{}
	for _, id := range panes {
		r := h.records[id]
		a := r.raw
		if a.Agent == "" || a.TabID == "" || seen[a.TabID] {
			continue
		}
		title := ""
		if r.snap != nil {
			title = r.snap.Title
		}
		if title == "" {
			switch a.Agent {
			case "claude":
				title = a.TerminalTitleStripped
			case "codex":
				title = codexTitle(a.TerminalTitleStripped)
			}
			// Other kinds' terminal titles haven't been seen; one that shows
			// the current step would rename the tab every few seconds.
		}
		if title = strings.TrimSpace(title); title == "" {
			continue
		}
		seen[a.TabID] = true
		out = append(out, TabTitle{TabID: a.TabID, AgentName: a.Name, Kind: a.Agent, Title: title})
	}
	return out
}
