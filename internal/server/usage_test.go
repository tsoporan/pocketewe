package server_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/coder/websocket"

	"github.com/tsoporan/pocketewe/internal/server"
	"github.com/tsoporan/pocketewe/internal/tailnet"
	"github.com/tsoporan/pocketewe/internal/usage"
)

func stateFile(t *testing.T, e env, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(e.stateDir, name))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}

// settle returns once everything sent before it on c was handled: usage has
// no ack, and the server reads a socket's messages in order.
func settle(t *testing.T, c *websocket.Conn) {
	t.Helper()
	send(t, c, map[string]any{"type": "ping", "id": "p1"})
	ack(t, c, "p1")
}

func note(id, text string) map[string]any {
	return map[string]any{"type": "feedback", "id": id, "note_id": "n-" + id, "at": "2026-12-12T10:00:00Z", "text": text,
		"context": map[string]any{"view": "agent", "over": []string{"terminal"}}}
}

func TestOwnersUseAndFeedbackAreKept(t *testing.T) {
	e := startWith(t, options{usage: true})
	c, snap := dialAs(t, e, owner)
	if !snap.Usage {
		t.Fatal("the snapshot doesn't say the log is on")
	}
	send(t, c, map[string]any{"type": "usage", "events": []any{map[string]any{"n": 1, "type": "tap", "what": "Show terminal"}}})
	settle(t, c)
	if got := stateFile(t, e, usage.File); !strings.Contains(got, `"event":{"n":1,"type":"tap","what":"Show terminal"}`) {
		t.Errorf("usage %q", got)
	}
	if got := stateFile(t, e, "audit.jsonl"); got != "" {
		t.Errorf("usage was audited: %q", got)
	}

	send(t, c, note("r1", "The keys are too small"))
	if a := ack(t, c, "r1"); !a.OK {
		t.Fatalf("feedback: %+v", a)
	}
	got := stateFile(t, e, usage.FeedbackFile)
	if !strings.Contains(got, `"id":"n-r1"`) || !strings.Contains(got, `"text":"The keys are too small"`) || !strings.Contains(got, `"over":["terminal"]`) {
		t.Errorf("feedback %q", got)
	}
	// The audit keeps its promise: a hash, never the text.
	if got := stateFile(t, e, "audit.jsonl"); !strings.Contains(got, `"method":"feedback"`) || strings.Contains(got, "too small") {
		t.Errorf("audit %q", got)
	}

	send(t, c, note("r2", "  "))
	wantCode(t, ack(t, c, "r2"), server.CodeInvalidRequest)
	nameless := note("r4", "hello")
	delete(nameless, "note_id")
	send(t, c, nameless)
	wantCode(t, ack(t, c, "r4"), server.CodeInvalidRequest)
	send(t, c, note("r3", strings.Repeat("x", usage.MaxText+1)))
	wantCode(t, ack(t, c, "r3"), server.CodeTooLong)
}

// Only the node's owner is recorded: not someone let in, and no one at all
// without --usage-log.
func TestNoOneElseIsRecorded(t *testing.T) {
	friend := tailnet.Peer{Login: "friend@example.com", UserID: 77, Node: "friend-phone"}
	for name, tc := range map[string]struct {
		o    options
		peer tailnet.Peer
	}{
		"a controller let in": {options{usage: true, allow: []string{friend.Login}}, friend},
		"a reader":            {options{usage: true, readers: []string{friend.Login}}, friend},
		"a tagged node":       {options{usage: true, selfTagged: true, allow: []string{owner.Login}}, owner},
		"the log is off":      {options{}, owner},
	} {
		t.Run(name, func(t *testing.T) {
			e := startWith(t, tc.o)
			c, snap := dialAs(t, e, tc.peer)
			if snap.Usage {
				t.Error("the snapshot says the log is on")
			}
			send(t, c, map[string]any{"type": "usage", "events": []any{map[string]any{"n": 1}}})
			settle(t, c)
			send(t, c, note("r1", "hello"))
			wantCode(t, ack(t, c, "r1"), server.CodeForbidden)
			if got := stateFile(t, e, usage.File) + stateFile(t, e, usage.FeedbackFile); got != "" {
				t.Errorf("recorded %q", got)
			}
		})
	}
}
