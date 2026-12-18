package integration

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func claude(t *testing.T, settings *string) Claude {
	t.Helper()
	dir := t.TempDir()
	if settings != nil {
		if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(*settings), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	return Claude{Dir: dir, Binary: "/opt/it's here/pocketewe"}
}

func content(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func install(t *testing.T, c Claude, want bool) {
	t.Helper()
	if changed, err := c.Install(); err != nil || changed != want {
		t.Fatalf("install: changed %v, %v; want %v", changed, err, want)
	}
}

func status(t *testing.T, c Claude) string {
	t.Helper()
	s, err := c.Status()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

const others = `{
  "$schema": "https://example.com/settings.json",
  "env": {"A": "1",   "B": "<&>"},
  "hooks": {
    "Stop": [
      {
        "hooks": [
          { "type": "command", "command": "\"$HOME/bin/notify\"", "timeout": 5 }
        ]
      }
    ]
  },
  "theme": "dark"
}
`

// Every other byte of the settings stays as it was, and uninstalling gives
// back the very file.
func TestInstallAndUninstall(t *testing.T) {
	theirs := `{"matcher": "Bash", "hooks": [{"type": "command", "command": "log-it"}]}`
	for name, before := range map[string]string{
		"other hooks":        others,
		"no hooks":           "{\n\t\"theme\": \"dark\"\n}\n",
		"on one line":        `{"theme": "dark", "hooks": {"Stop": []}}`,
		"nothing in it":      "{}\n",
		"their own for it":   "{\n  \"hooks\": {\n    \"PermissionRequest\": [\n      " + theirs + "\n    ]\n  }\n}\n",
		"theirs, one line":   `{"hooks":{"PermissionRequest":[` + theirs + `]}}`,
		"hooks in the midst": "{\n  \"hooks\": {\n    \"PermissionRequest\": [\n      " + theirs + ",\n      " + theirs + "\n    ],\n    \"Stop\": []\n  },\n  \"z\": [1, 2]\n}",
	} {
		t.Run(name, func(t *testing.T) {
			c := claude(t, &before)
			if s := status(t, c); s != "not installed" {
				t.Errorf("status %q", s)
			}
			install(t, c, true)
			after := content(t, c.Settings())
			var got struct {
				Hooks map[string][]struct {
					Hooks []hookCommand `json:"hooks"`
				} `json:"hooks"`
			}
			if err := json.Unmarshal([]byte(after), &got); err != nil {
				t.Fatalf("%v in\n%s", err, after)
			}
			asks := got.Hooks[event]
			if n := strings.Count(before, "log-it"); len(asks) != n+1 || asks[n].Hooks[0] != c.group().Hooks[0] {
				t.Errorf("entries %+v", asks)
			}
			if !asks[len(asks)-1].Hooks[0].Async {
				t.Error("Claude Code would wait for the hook")
			}
			if content(t, c.Settings()+BackupSuffix) != before {
				t.Error("no copy of the settings as they were")
			}
			if fi, _ := os.Stat(c.Settings()); fi.Mode().Perm() != 0o640 {
				t.Errorf("mode %v", fi.Mode())
			}
			if s := status(t, c); s != "current (v1)" {
				t.Errorf("status %q", s)
			}
			install(t, c, false)
			if content(t, c.Settings()) != after {
				t.Error("a second install changed the settings")
			}
			if changed, err := c.Uninstall(); err != nil || !changed {
				t.Fatalf("uninstall: %v %v", changed, err)
			}
			if got := content(t, c.Settings()); compact(got) != compact(before) || name != "nothing in it" && name != "on one line" && got != before {
				t.Errorf("after uninstall:\n%s\nwant\n%s", got, before)
			}
			if _, err := os.Stat(c.Script()); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("script: %v", err)
			}
			if changed, err := c.Uninstall(); err != nil || changed {
				t.Errorf("second uninstall: %v %v", changed, err)
			}
		})
	}
}

func compact(s string) string { return strings.Join(strings.Fields(s), "") }

func TestInstallWithoutSettings(t *testing.T) {
	c := claude(t, nil)
	install(t, c, true)
	if !strings.HasPrefix(content(t, c.Settings()), "{\n  \"hooks\": {\n    \"PermissionRequest\": [\n") {
		t.Errorf("settings\n%s", content(t, c.Settings()))
	}
	if _, err := os.Stat(c.Settings() + BackupSuffix); !errors.Is(err, os.ErrNotExist) {
		t.Error("a copy of nothing")
	}
}

// A second config dir that links to the first stays linked, and both name the
// same files.
func TestInstallThroughLinks(t *testing.T) {
	before := others
	first := claude(t, &before)
	if err := os.Mkdir(filepath.Join(first.Dir, "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	second := Claude{Dir: t.TempDir(), Binary: first.Binary}
	for _, name := range []string{"settings.json", "hooks"} {
		if err := os.Symlink(filepath.Join(first.Dir, name), filepath.Join(second.Dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	install(t, second, true)
	if fi, err := os.Lstat(filepath.Join(second.Dir, "settings.json")); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Error("the link was replaced by a file")
	}
	install(t, first, false)
	if s := status(t, first); s != "current (v1)" {
		t.Errorf("status %q", s)
	}
}

func TestLeavesOthersAlone(t *testing.T) {
	for name, bad := range map[string]string{"broken": `{"hooks": {`, "a comment": "{\n  // mine\n  \"a\": 1\n}", "a list": `[]`, "odd hooks": `{"hooks": []}`, "odd event": `{"hooks": {"PermissionRequest": {}}}`} {
		c := claude(t, &bad)
		if _, err := c.Install(); err == nil {
			t.Errorf("%s: installed", name)
		}
		if _, err := os.Stat(c.Script()); content(t, c.Settings()) != bad || !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: something changed", name)
		}
	}
	c := claude(t, nil)
	if err := os.Mkdir(filepath.Join(c.Dir, "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(c.Script(), []byte("#!/bin/sh\necho mine\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Install(); !errors.Is(err, ErrForeign) {
		t.Errorf("install over someone's script: %v", err)
	}
	if _, err := c.Uninstall(); !errors.Is(err, ErrForeign) || !strings.Contains(content(t, c.Script()), "mine") {
		t.Errorf("uninstall of someone's script: %v", err)
	}
	if s := status(t, c); !strings.HasPrefix(s, "not ours") {
		t.Errorf("status %q", s)
	}
}

func TestStatus(t *testing.T) {
	before := others
	c := claude(t, &before)
	install(t, c, true)
	moved := c
	moved.Binary = "/usr/local/bin/pocketewe"
	if s := status(t, moved); s != "outdated (v1); install it again" {
		t.Errorf("another binary: %q", s)
	}
	install(t, moved, true)
	if s := status(t, moved); s != "current (v1)" || strings.Count(content(t, c.Settings()), scriptName) != 1 {
		t.Errorf("after the upgrade: %q", s)
	}
	off := strings.Replace(content(t, c.Settings()), `"theme": "dark"`, `"disableAllHooks": true`, 1)
	if err := os.WriteFile(c.Settings(), []byte(off), 0o600); err != nil {
		t.Fatal(err)
	}
	if s := status(t, moved); !strings.Contains(s, "disableAllHooks") {
		t.Errorf("hooks off: %q", s)
	}
	if err := os.Remove(c.Script()); err != nil {
		t.Fatal(err)
	}
	if s := status(t, moved); !strings.HasPrefix(s, "broken: the settings run") {
		t.Errorf("no script: %q", s)
	}
	install(t, moved, true)
	if err := os.WriteFile(c.Settings(), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if s := status(t, moved); !strings.HasPrefix(s, "broken: the script is there") {
		t.Errorf("no entry: %q", s)
	}
}

// The script, run as Claude Code runs it, prints nothing and succeeds whatever
// the binary does, and passes the event on only inside herdr.
func TestScript(t *testing.T) {
	dir := t.TempDir()
	bin, seen := filepath.Join(dir, "pocket 'ewe"), filepath.Join(dir, "seen")
	c := Claude{Dir: filepath.Join(dir, "config"), Binary: bin}
	install(t, c, true)
	run := func(env ...string) {
		t.Helper()
		cmd := exec.Command("sh", "-c", c.group().Hooks[0].Command)
		cmd.Stdin, cmd.Env = strings.NewReader(`{"hook_event_name":"PermissionRequest"}`), append([]string{"PATH=" + os.Getenv("PATH"), "SEEN=" + seen}, env...)
		if out, err := cmd.CombinedOutput(); err != nil || len(out) > 0 {
			t.Errorf("%v: %q, %v", env, out, err)
		}
	}
	inHerdr := []string{"HERDR_PANE_ID=w1:p1", "HERDR_SOCKET_PATH=/h.sock"}
	run(inHerdr...) // no binary
	fake := "#!/bin/sh\n{ echo \"$@\"; cat; } >>\"$SEEN\"\necho '{\"decision\":\"allow\"}'\necho oops >&2\nexit 2\n"
	if err := os.WriteFile(bin, []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	run()
	if _, err := os.Stat(seen); !errors.Is(err, os.ErrNotExist) {
		t.Error("ran outside herdr")
	}
	run(inHerdr...)
	if got := content(t, seen); got != "hook claude\n"+`{"hook_event_name":"PermissionRequest"}` {
		t.Errorf("the binary got %q", got)
	}
}
