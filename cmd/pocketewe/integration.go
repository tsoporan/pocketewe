package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/tsoporan/pocketewe/internal/integration"
)

const integrationUsage = "usage: pocketewe integration install|uninstall|status [--claude-config-dir DIR] [claude]"

// runIntegration puts pocketewe's hook into Claude Code, takes it out, or says
// how it stands.
func runIntegration(_ context.Context, args []string, stdout io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("%w: %s", errUsage, integrationUsage)
	}
	fs := flag.NewFlagSet("integration "+args[0], flag.ContinueOnError)
	dir := fs.String("claude-config-dir", "", "Claude Code's config dir (default ~/.claude, and $CLAUDE_CONFIG_DIR when it has its own settings)")
	fs.Usage = func() { fmt.Fprintln(fs.Output(), integrationUsage); fs.PrintDefaults() }
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return err
		}
		return errUsage
	}
	if fs.NArg() > 1 || fs.NArg() == 1 && fs.Arg(0) != "claude" {
		return fmt.Errorf("%w: only claude has an integration so far", errUsage)
	}
	var run func(integration.Claude) error
	switch args[0] {
	case "install":
		run = func(c integration.Claude) error {
			changed, err := c.Install()
			switch {
			case err != nil:
				return err
			case !changed:
				fmt.Fprintf(stdout, "claude: already there (%s)\n", c.Script())
			default:
				fmt.Fprintf(stdout, "claude: installed %s, run from %s (the file as it was: %s)\n", c.Script(), c.Settings(), filepath.Base(c.Settings())+integration.BackupSuffix)
				fmt.Fprintln(stdout, "Sessions that are open pick it up by themselves. It only tells pocketewe who asks; it never answers.")
			}
			return nil
		}
	case "uninstall":
		run = func(c integration.Claude) error {
			changed, err := c.Uninstall()
			switch {
			case err != nil:
				return err
			case !changed:
				fmt.Fprintln(stdout, "claude: not installed")
			default:
				fmt.Fprintf(stdout, "claude: removed %s and its entry in %s\n", c.Script(), c.Settings())
			}
			return nil
		}
	case "status":
		run = func(c integration.Claude) error {
			s, err := c.Status()
			if err != nil {
				return err
			}
			fmt.Fprintf(stdout, "claude: %s (%s)\n", s, c.Script())
			return nil
		}
	default:
		return fmt.Errorf("%w: %s", errUsage, integrationUsage)
	}
	all, err := claudeIntegrations(*dir)
	if err != nil {
		return err
	}
	for _, c := range all {
		if err := run(c); err != nil {
			return err
		}
	}
	return nil
}

// claudeIntegrations is Claude Code's integration in dir, or, without one, in
// each config dir that has settings of its own: a second config dir often
// links to the first one's.
func claudeIntegrations(dir string) ([]integration.Claude, error) {
	bin, err := os.Executable()
	if err != nil {
		return nil, err
	}
	if bin, err = filepath.EvalSymlinks(bin); err != nil {
		return nil, err
	}
	dirs := []string{dir}
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		dirs = []string{filepath.Join(home, ".claude")}
		if env := os.Getenv("CLAUDE_CONFIG_DIR"); env != "" {
			dirs = append(dirs, env)
		}
	}
	var out []integration.Claude
	seen := map[string]bool{}
	for _, d := range dirs {
		if d, err = filepath.Abs(d); err != nil {
			return nil, err
		}
		c := integration.Claude{Dir: d, Binary: bin}
		if key := c.Settings(); !seen[key] {
			seen[key] = true
			out = append(out, c)
		}
	}
	return out, nil
}
