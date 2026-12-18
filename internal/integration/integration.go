// Package integration puts pocketewe's hook into a coding agent: a small
// script, and the entry in the agent's settings that runs it. The script only
// tells pocketewe who asks for an OK; it never answers, prints or fails.
package integration

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Version is the script's. Raise it with any change to the script or to its
// entry in the settings.
const Version = 1

const (
	scriptName = "pocketewe-ask.sh"
	marker     = "# Managed by pocketewe integration install; pocketewe integration uninstall removes it."
	event      = "PermissionRequest"
)

// ErrForeign means the script's place is taken by a file pocketewe didn't
// write.
var ErrForeign = errors.New("it was not written by pocketewe integration install")

// Claude is Claude Code's integration in one config dir.
type Claude struct {
	Dir    string // the config dir, such as ~/.claude
	Binary string // the absolute path of the pocketewe the script runs
}

// hooksDir is the real path of the dir's hooks/, so that two config dirs that
// share it name the same script.
func (c Claude) hooksDir() string {
	p := filepath.Join(c.Dir, "hooks")
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return real
	}
	if real, err := filepath.EvalSymlinks(c.Dir); err == nil {
		return filepath.Join(real, "hooks")
	}
	return p
}

// Script is the script's path.
func (c Claude) Script() string { return filepath.Join(c.hooksDir(), scriptName) }

// Settings is the real path of the settings file: writing to a symlink's own
// path would replace the link.
func (c Claude) Settings() string {
	p := filepath.Join(c.Dir, "settings.json")
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return real
	}
	return p
}

func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func (c Claude) script() string {
	bin := shQuote(c.Binary)
	return fmt.Sprintf(`#!/bin/sh
%s
# POCKETEWE_INTEGRATION=claude
# POCKETEWE_INTEGRATION_VERSION=%d
# Tells the pocketewe on this computer which agent asks for an OK, so the phone
# can say so. It never answers for you, prints nothing and always succeeds.
[ -n "${HERDR_PANE_ID:-}" ] && [ -n "${HERDR_SOCKET_PATH:-}" ] && [ -x %s ] || exit 0
%s hook claude >/dev/null 2>&1
exit 0
`, marker, Version, bin, bin)
}

// group is the settings' entry. Async: Claude Code doesn't wait for the script
// and ignores whatever it might return.
func (c Claude) group() hookGroup {
	return hookGroup{Hooks: []hookCommand{{Type: "command", Command: "sh " + shQuote(c.Script()), Async: true, Timeout: 5}}}
}

// Install writes the script and its entry in the settings. It reports whether
// anything changed.
func (c Claude) Install() (changed bool, err error) {
	if _, err := c.owned(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	old, err := readSettings(c.Settings())
	if err != nil {
		return false, err
	}
	next, err := with(old, event, scriptName, c.group())
	if err != nil {
		return false, fmt.Errorf("%s: %w; nothing was changed", c.Settings(), err)
	}
	// The script first: an entry without its script would show as a failed
	// hook at every prompt.
	if now, err := os.ReadFile(c.Script()); err != nil || string(now) != c.script() {
		if err := os.MkdirAll(c.hooksDir(), 0o755); err != nil {
			return false, err
		}
		if err := replace(c.Script(), []byte(c.script()), 0o755); err != nil {
			return false, err
		}
		changed = true
	}
	wrote, err := writeSettings(c.Settings(), old, next)
	return changed || wrote, err
}

// Uninstall takes both out again and reports whether there was anything.
func (c Claude) Uninstall() (changed bool, err error) {
	ours, err := c.owned()
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	old, err := readSettings(c.Settings())
	if err != nil {
		return false, err
	}
	if len(bytes.TrimSpace(old)) > 0 {
		next, err := without(old, event, scriptName)
		if err != nil {
			return false, fmt.Errorf("%s: %w; nothing was changed", c.Settings(), err)
		}
		if changed, err = writeSettings(c.Settings(), old, next); err != nil {
			return changed, err
		}
	}
	if ours {
		return true, os.Remove(c.Script())
	}
	return changed, nil
}

var versionLine = regexp.MustCompile(`(?m)^# POCKETEWE_INTEGRATION_VERSION=(\d+)$`)

// Status says in a few words how the integration stands.
func (c Claude) Status() (string, error) {
	script, err := os.ReadFile(c.Script())
	have := err == nil
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	b, err := readSettings(c.Settings())
	if err != nil {
		return "", err
	}
	var w where
	if len(bytes.TrimSpace(b)) > 0 {
		if w, err = locate(b, event, scriptName); err != nil {
			return "", fmt.Errorf("%s: %w", c.Settings(), err)
		}
	}
	runs := len(w.ours) > 0
	switch {
	case have && !bytes.Contains(script, []byte(marker+"\n")):
		return "not ours: " + ErrForeign.Error(), nil
	case !have && !runs:
		return "not installed", nil
	case !have:
		return "broken: the settings run a script that isn't there; install it again", nil
	case !runs:
		return "broken: the script is there but the settings don't run it; install it again", nil
	}
	version := "an unknown version"
	if m := versionLine.FindSubmatch(script); m != nil {
		version = "v" + string(m[1])
	}
	if string(script) != c.script() || len(w.ours) > 1 || !sameValue(w.text[0], c.group()) {
		return "outdated (" + version + "); install it again", nil
	}
	var off struct {
		DisableAllHooks bool `json:"disableAllHooks"`
	}
	if json.Unmarshal(b, &off) == nil && off.DisableAllHooks {
		return "installed (" + version + "), but the settings turn every hook off (disableAllHooks)", nil
	}
	return "current (" + version + ")", nil
}

// owned reports whether the script is there and ours; ErrForeign when it is
// someone else's.
func (c Claude) owned() (bool, error) {
	b, err := os.ReadFile(c.Script())
	if err != nil {
		return false, err
	}
	if !bytes.Contains(b, []byte(marker+"\n")) {
		return false, fmt.Errorf("%s: %w", c.Script(), ErrForeign)
	}
	return true, nil
}

func readSettings(p string) ([]byte, error) {
	b, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return b, err
}

// BackupSuffix names the copy of the settings made before each change.
const BackupSuffix = ".before-pocketewe"

// writeSettings replaces old, as it was read from p, with next. It keeps a
// copy of old beside it and refuses when the file changed meanwhile.
func writeSettings(p string, old, next []byte) (bool, error) {
	if bytes.Equal(old, next) {
		return false, nil
	}
	if !json.Valid(next) { // never write what the agent couldn't read
		return false, fmt.Errorf("%s: the edit went wrong; nothing was changed", p)
	}
	mode := fs.FileMode(0o600)
	if fi, err := os.Stat(p); err == nil {
		mode = fi.Mode().Perm()
	}
	if old != nil {
		if err := replace(p+BackupSuffix, old, mode); err != nil {
			return false, err
		}
	}
	if now, err := readSettings(p); err != nil {
		return false, err
	} else if !bytes.Equal(now, old) {
		return false, fmt.Errorf("%s changed just now; run it again", p)
	}
	return true, replace(p, next, mode)
}

// replace writes a file whole or not at all.
func replace(p string, b []byte, mode fs.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(p), "."+filepath.Base(p)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // gone already once renamed
	_, err = f.Write(b)
	if err == nil {
		err = f.Chmod(mode)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), p)
}
