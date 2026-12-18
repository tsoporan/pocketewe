package hook

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tsoporan/pocketewe/internal/harness"
)

// runtimeDir gives the test its own XDG_RUNTIME_DIR, short enough for a
// socket's path.
func runtimeDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "hk")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	t.Setenv("XDG_RUNTIME_DIR", dir)
	return dir
}

func serve(t *testing.T, herdr string) <-chan Message {
	t.Helper()
	l, err := Listen(herdr)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	got := make(chan Message, 4)
	go Serve(ctx, l, func(m Message) { got <- m })
	return got
}

func TestSendReachesItsOwnHerdr(t *testing.T) {
	dir := runtimeDir(t)
	live, trial := serve(t, "/run/herdr/live.sock"), serve(t, "/run/herdr/trial.sock")
	m := Message{Pane: "w1:p1", Kind: "claude", Ask: harness.Ask{Session: "s", Agent: "a1", Tool: "Bash", Input: json.RawMessage(`{"command":"ls"}`)}}
	if err := Send("/run/herdr/trial.sock", m); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-trial:
		if got.Pane != m.Pane || got.Ask.Agent != "a1" || string(got.Ask.Input) != `{"command":"ls"}` {
			t.Errorf("got %+v", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("nothing came")
	}
	if len(live) != 0 {
		t.Error("the other herdr's pocketewe heard of it")
	}
	if fi, err := os.Stat(filepath.Join(dir, "pocketewe")); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("dir %v %v", fi, err)
	}
	p, _ := SocketPath("/run/herdr/live.sock")
	if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("socket %v %v", fi, err)
	}
}

func TestListen(t *testing.T) {
	runtimeDir(t)
	serve(t, "/h.sock")
	if _, err := Listen("/h.sock"); !errors.Is(err, ErrTaken) {
		t.Errorf("second listener: %v", err)
	}
	// A file that a crashed process left is replaced.
	p, _ := SocketPath("/crashed.sock")
	l, err := net.Listen("unix", p)
	if err != nil {
		t.Fatal(err)
	}
	l.(*net.UnixListener).SetUnlinkOnClose(false)
	l.Close()
	if _, err := os.Stat(p); err != nil {
		t.Fatal("no left-over socket to test with")
	}
	serve(t, "/crashed.sock")
}

// Whatever state pocketewe is in, the agent's hook is soon over.
func TestSendNeverWaits(t *testing.T) {
	runtimeDir(t)
	if err := Send("/nobody.sock", Message{Pane: "p"}); err == nil {
		t.Error("sent to nobody")
	}
	p, _ := SocketPath("/stuck.sock")
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("unix", p) // never accepts or reads
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	big := json.RawMessage(`"` + strings.Repeat("x", maxMessage-1000) + `"`)
	began := time.Now()
	_ = Send("/stuck.sock", Message{Pane: "p", Ask: harness.Ask{Input: big}})
	if took := time.Since(began); took > time.Second {
		t.Errorf("took %v", took)
	}
	if err := Send("/stuck.sock", Message{Pane: "p", Ask: harness.Ask{Input: json.RawMessage(`"` + strings.Repeat("x", maxMessage) + `"`)}}); err == nil {
		t.Error("an endless message was sent")
	}
}
