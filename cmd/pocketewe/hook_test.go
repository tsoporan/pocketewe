package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tsoporan/pocketewe/internal/hook"
)

// stdin makes text the process's standard input for the test.
func stdin(t *testing.T, text string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "in")
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdin
	os.Stdin = f
	t.Cleanup(func() { os.Stdin = old; f.Close() })
}

func TestHookCommand(t *testing.T) {
	const herdr = "/run/herdr/test.sock"
	l, err := hook.Listen(herdr)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got := make(chan hook.Message, 1)
	go hook.Serve(ctx, l, func(m hook.Message) { got <- m })

	t.Setenv("HERDR_PANE_ID", "w1:p1")
	t.Setenv("HERDR_SOCKET_PATH", herdr)
	quiet := func(args ...string) {
		t.Helper()
		if out, err := run(t, append([]string{"hook"}, args...)...); err != nil || out != "" {
			t.Errorf("hook %v: %q, %v", args, out, err)
		}
	}
	for _, in := range []string{"", "not json", `{"hook_event_name":"PreToolUse","session_id":"s","tool_name":"Bash"}`} {
		stdin(t, in)
		quiet("claude")
	}
	quiet()
	quiet("someone")
	stdin(t, `{"hook_event_name":"PermissionRequest","session_id":"s1","agent_id":"a1","agent_type":"Explore","cwd":"/home/dev","tool_name":"Bash","tool_input":{"command":"ls","description":"List it"},"permission_suggestions":[]}`)
	quiet("claude")
	select {
	case m := <-got:
		if m.Pane != "w1:p1" || m.Kind != "claude" || m.Ask.Session != "s1" || m.Ask.Agent != "a1" || m.Ask.Type != "Explore" ||
			m.Ask.Cwd != "/home/dev" || m.Ask.Kind != "execute" || m.Ask.About != "List it" || !strings.Contains(string(m.Ask.Input), `"command":"ls"`) || time.Since(m.Ask.At) > time.Minute {
			t.Errorf("message %+v", m)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("nothing came, or something else came first")
	}
	// No pocketewe running: still quiet.
	t.Setenv("HERDR_SOCKET_PATH", "/run/herdr/other.sock")
	stdin(t, `{"hook_event_name":"PermissionRequest","session_id":"s1","tool_name":"Bash"}`)
	quiet("claude")
}

func TestIntegrationCommand(t *testing.T) {
	home, _ := os.UserHomeDir() // TestMain's
	main, second := filepath.Join(home, ".claude"), filepath.Join(home, ".claude-work")
	for _, d := range []string{main, second} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.RemoveAll(d) })
	}
	if err := os.WriteFile(filepath.Join(main, "settings.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(main, "settings.json"), filepath.Join(second, "settings.json")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", second)
	want := func(text string, args ...string) {
		t.Helper()
		out, err := run(t, append([]string{"integration"}, args...)...)
		if err != nil || !strings.Contains(out, text) {
			t.Errorf("integration %v: %q, %v; want %q", args, out, err, text)
		}
		if n := strings.Count(out, "claude: "); n != 1 {
			t.Errorf("integration %v names the shared settings %d times", args, n)
		}
	}
	want("not installed", "status")
	want("installed "+main, "install", "claude")
	want("already there", "install")
	want("current (v1)", "status")
	want("removed", "uninstall")
	want("not installed", "uninstall")
	for _, args := range [][]string{{}, {"fix"}, {"install", "codex"}, {"install", "--nope"}} {
		if _, err := run(t, append([]string{"integration"}, args...)...); !errors.Is(err, errUsage) {
			t.Errorf("integration %v: %v, want a usage error", args, err)
		}
	}
	alone := t.TempDir()
	want("installed "+alone, "install", "--claude-config-dir", alone)
	if _, err := os.Stat(filepath.Join(main, "hooks", "pocketewe-ask.sh")); !errors.Is(err, os.ErrNotExist) {
		t.Error("--claude-config-dir reached the default dir")
	}
}
