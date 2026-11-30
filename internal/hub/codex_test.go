package hub_test

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tsoporan/herdr-pocket/internal/fakeherdr"
	"github.com/tsoporan/herdr-pocket/internal/herdr"
	"github.com/tsoporan/herdr-pocket/internal/hub"
	"github.com/tsoporan/herdr-pocket/internal/transcript"
)

var codexFixtures = filepath.Join("..", "fakeherdr", "testdata", "codex")

// codexAgent is a Codex pane herdr reports no session for, titled the way
// Codex titles its terminal.
func codexAgent(fx *fakeherdr.Fixture, title string, status herdr.Status) herdr.Agent {
	a := fx.Agents[0]
	a.PaneID, a.TerminalID, a.Name, a.Agent, a.DisplayAgent = "w1:p8", "term_codex", "", "codex", ""
	a.TerminalTitle, a.TerminalTitleStripped, a.Tokens = title, title, nil
	a.Cwd, a.AgentStatus, a.AgentSession = "/home/dev/src/docs", status, nil
	fx.Agents = append(fx.Agents, a)
	return a
}

func agentLine(t *testing.T, h *hub.Hub, paneID string) string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		snap, sub, err := h.Subscribe()
		if err != nil {
			t.Fatal(err)
		}
		sub.Close()
		for _, a := range snap.Agents {
			if a.PaneID == paneID && a.Line != "" {
				return a.Line
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("no line for %s", paneID)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// A Codex pane is read from its thread, found by its terminal title.
func TestCodexReadByTitle(t *testing.T) {
	fx := fakeherdr.Studio()
	a := codexAgent(&fx, "Format order dates | docs", herdr.StatusDone)
	h := newHub(fakeWith(t, fx))
	h.SetReader("codex", transcript.NewCodexReader(codexFixtures))
	if err := h.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if line := agentLine(t, h, a.PaneID); !strings.Contains(line, "formatOrderDate") {
		t.Errorf("line %q, want it from the thread", line)
	}
}
