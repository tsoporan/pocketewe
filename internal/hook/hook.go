// Package hook carries what a coding agent's own hook reports to the running
// pocketewe: which agent asks for an OK, and for what.
//
// The agent runs `pocketewe hook <kind>` (see internal/integration), which
// sends one Message over a Unix socket and exits. Nothing comes back, and a
// pocketewe that isn't there is no error: the agent must never wait for it or
// hear of it. A message can hold a command or a file's text, so it is kept in
// memory only and never logged.
package hook

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/tsoporan/pocketewe/internal/harness"
)

// Message is one report.
type Message struct {
	Pane string      `json:"pane"`
	Kind string      `json:"kind"` // herdr's agent kind
	Ask  harness.Ask `json:"ask"`
}

const (
	// sendWait bounds the whole of Send; readWait a message's arrival.
	sendWait = 100 * time.Millisecond
	readWait = time.Second
	// maxMessage bounds a message. A longer one (a huge file written) isn't
	// sent: the session's records then say who asks.
	maxMessage = 1 << 20
)

// ErrTaken means another pocketewe for the same herdr gets the reports.
var ErrTaken = errors.New("hook: another pocketewe listens for this herdr")

// SocketPath is the socket for the herdr at herdrSocket. Each herdr has its
// own, so that a test session's agents never reach the real app.
func SocketPath(herdrSocket string) (string, error) {
	run := os.Getenv("XDG_RUNTIME_DIR") // this user's alone, unlike os.TempDir
	if run == "" {
		return "", errors.New("hook: XDG_RUNTIME_DIR is not set")
	}
	p, err := filepath.Abs(herdrSocket)
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(p); err == nil {
		p = real
	}
	sum := sha256.Sum256([]byte(p))
	return filepath.Join(run, "pocketewe", hex.EncodeToString(sum[:6])+".sock"), nil
}

// Send reports m to the pocketewe of the herdr at herdrSocket.
func Send(herdrSocket string, m Message) error {
	p, err := SocketPath(herdrSocket)
	if err != nil {
		return err
	}
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if len(b) > maxMessage {
		return fmt.Errorf("hook: %d bytes is too long", len(b))
	}
	until := time.Now().Add(sendWait)
	c, err := net.DialTimeout("unix", p, sendWait)
	if err != nil {
		return err
	}
	defer c.Close()
	if err := c.SetDeadline(until); err != nil {
		return err
	}
	_, err = c.Write(b)
	return err
}

// Listen takes the socket for the herdr at herdrSocket. It returns ErrTaken
// when another process listens on it, and replaces one a crash left behind.
func Listen(herdrSocket string) (net.Listener, error) {
	p, err := SocketPath(herdrSocket)
	if err != nil {
		return nil, err
	}
	dir := filepath.Dir(p)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, err
	}
	if c, err := net.DialTimeout("unix", p, sendWait); err == nil {
		c.Close()
		return nil, ErrTaken
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	l, err := net.Listen("unix", p) // closing it removes the file
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(p, 0o600); err != nil {
		l.Close()
		return nil, err
	}
	return l, nil
}

// Serve calls got with each message until ctx is done, then closes l.
func Serve(ctx context.Context, l net.Listener, got func(Message)) {
	stop := context.AfterFunc(ctx, func() { l.Close() })
	defer stop()
	defer l.Close()
	for {
		c, err := l.Accept()
		if err != nil {
			if ctx.Err() == nil {
				log.Printf("hook: %v; who asks now comes from the sessions' records alone", err)
			}
			return
		}
		go func() {
			defer c.Close()
			_ = c.SetReadDeadline(time.Now().Add(readWait))
			b, err := io.ReadAll(io.LimitReader(c, maxMessage+1))
			var m Message
			if err != nil || len(b) == 0 || len(b) > maxMessage || json.Unmarshal(b, &m) != nil || m.Pane == "" {
				return // Listen's own probe, or nothing of ours
			}
			got(m)
		}()
	}
}
