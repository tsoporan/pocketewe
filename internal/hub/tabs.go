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
	Title     string
}

// TabTitles is one title per tab that has an agent with one: the session's
// title (Claude Code, agy), else the terminal title the agent sets, without
// Codex's " | <repo>" suffix. A tab with several agents takes its first
// pane's.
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
			title = a.TerminalTitleStripped
			if a.Agent == "codex" {
				if i := strings.LastIndex(title, " | "); i > 0 {
					title = title[:i]
				}
			}
		}
		if title = strings.TrimSpace(title); title == "" {
			continue
		}
		seen[a.TabID] = true
		out = append(out, TabTitle{TabID: a.TabID, AgentName: a.Name, Title: title})
	}
	return out
}
