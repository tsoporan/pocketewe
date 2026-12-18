package hub_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tsoporan/pocketewe/internal/answer"
	"github.com/tsoporan/pocketewe/internal/fakeherdr"
	"github.com/tsoporan/pocketewe/internal/herdr"
	"github.com/tsoporan/pocketewe/internal/hub"
	"github.com/tsoporan/pocketewe/internal/push"
	"github.com/tsoporan/pocketewe/internal/transcript"
)

// An agy agent blocked on a command approval: its session names the
// command, the screen shows the same one, so the question carries it with
// push buttons. A screen showing another command gets no buttons.
func TestAgyQuestionFromItsSession(t *testing.T) {
	fx := fakeherdr.Studio()
	a := fx.Agents[0]
	a.PaneID, a.TerminalID, a.Name, a.Agent, a.DisplayAgent = "w1:p9", "term_agy", "tidy-build", "agy", ""
	a.TerminalTitle, a.TerminalTitleStripped, a.Tokens = "", "", nil
	a.AgentStatus = herdr.StatusBlocked
	a.AgentSession = &herdr.AgentSession{Source: "herdr:antigravity_cli", Agent: "agy", Kind: "id", Value: "0a6e9f2c-1d5b-4c8e-9a71-3f2b8c4d5e60"}
	fx.Agents = append(fx.Agents, a)
	srv := fakeWith(t, fx)
	screen, err := os.ReadFile(filepath.Join("..", "answer", "testdata", "agy-permission.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.SetScreen(a.PaneID, string(screen)); err != nil {
		t.Fatal(err)
	}
	h := newHub(srv)
	h.SetReader("agy", transcript.NewAgyReader(filepath.Join("..", "fakeherdr", "testdata", "agy")))
	if err := h.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for !h.Has(a.PaneID) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	q, err := h.Question(t.Context(), a.PaneID)
	if err != nil || q == nil {
		t.Fatalf("question %v, %v", q, err)
	}
	if q.Kind != answer.KindPermission || q.Command == nil || *q.Command != "rm -rf dist && bun run build" || q.ScreenOnly {
		t.Fatalf("question %+v", q)
	}
	if allow, deny, ok := push.NotifyKeys(q); !ok || allow != "1" || deny != "4" {
		t.Errorf("push keys %q %q %v", allow, deny, ok)
	}

	// The session's command, but with a blank line it doesn't have, or lines
	// hidden that it doesn't have either.
	for _, shown := range []string{"rm -rf dist &&\n\n   bun run build", "rm -rf dist && bun run build\n   ⋯ (2 lines hidden)"} {
		if err := srv.SetScreen(a.PaneID, strings.Replace(string(screen), "rm -rf dist && bun run build", shown, 1)); err != nil {
			t.Fatal(err)
		}
		q, err = h.Question(t.Context(), a.PaneID)
		if err != nil || q == nil {
			t.Fatalf("question %v, %v", q, err)
		}
		if _, _, ok := push.NotifyKeys(q); ok || len(q.Options) != 0 || q.Kind != answer.KindUnknown || !strings.Contains(q.Screen, "bun run build") {
			t.Errorf("%q: buttons %v, question %+v", shown, ok, q)
		}
	}

	// The screen asks about a different command than the session's.
	other := strings.Replace(string(screen), "rm -rf dist && bun run build", "rm -rf node_modules", 1)
	if err := srv.SetScreen(a.PaneID, other); err != nil {
		t.Fatal(err)
	}
	q, err = h.Question(t.Context(), a.PaneID)
	if err != nil || q == nil {
		t.Fatalf("question %v, %v", q, err)
	}
	if _, _, ok := push.NotifyKeys(q); ok || q.Command == nil || *q.Command != "rm -rf node_modules" {
		t.Errorf("mismatched command: buttons %v, command %v", ok, q.Command)
	}
}

// An agy agent without a herdr name shows its session's title.
func TestAgyNameFromItsSession(t *testing.T) {
	fx := fakeherdr.Studio()
	a := fx.Agents[0]
	a.PaneID, a.TerminalID, a.Name, a.Agent, a.DisplayAgent = "w1:p9", "term_agy", "", "agy", ""
	a.TerminalTitle, a.TerminalTitleStripped, a.Title = "", "", ""
	a.AgentStatus = herdr.StatusIdle
	a.AgentSession = &herdr.AgentSession{Source: "herdr:antigravity_cli", Agent: "agy", Kind: "id", Value: "0a6e9f2c-1d5b-4c8e-9a71-3f2b8c4d5e60"}
	fx.Agents = append(fx.Agents, a)
	h := newHub(fakeWith(t, fx))
	h.SetReader("agy", transcript.NewAgyReader(filepath.Join("..", "fakeherdr", "testdata", "agy")))
	if err := h.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	snap, sub, err := h.Subscribe()
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	i := slices.IndexFunc(snap.Agents, func(x hub.Agent) bool { return x.PaneID == a.PaneID })
	if i < 0 || snap.Agents[i].Name != "Clear the stale build folder" {
		t.Errorf("agents %+v", snap.Agents)
	}
}
