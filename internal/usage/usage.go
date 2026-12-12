// Package usage keeps a private record of how the node's owner uses the app
// (--usage-log): what was opened, tapped and sent, in usage.jsonl, and the
// feedback they write, in feedback.jsonl. Both are in the state dir, mode
// 0600, one JSON object a line. Unlike the audit log it holds what was sent
// to an agent, as written, so it is off unless asked for.
package usage

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// The files' names inside the state dir. usage.jsonl becomes OldFile, in
// place of the one before, once it is over maxFile bytes.
const (
	File         = "usage.jsonl"
	OldFile      = "usage.1.jsonl"
	FeedbackFile = "feedback.jsonl"
)

const (
	maxFile = 20 << 20
	// MaxEvents and MaxEvent bound one message's events, and each one's bytes.
	MaxEvents = 100
	MaxEvent  = 12 << 10
	// MaxText and MaxContext bound a note and what goes with it, in bytes.
	MaxText    = 8000
	MaxContext = 48 << 10
)

// Log is an open usage log; it is safe for concurrent use.
type Log struct {
	dir string
	max int64
	now func() time.Time

	mu    sync.Mutex
	usage *os.File
	size  int64
	notes *os.File
	saved map[string]bool // the ids of the notes kept since Open
}

// Open opens both files for appending, making the state dir (0700) and the
// files (0600) if needed.
func Open(stateDir string) (*Log, error) {
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return nil, fmt.Errorf("usage: %w", err)
	}
	l := &Log{dir: stateDir, max: maxFile, now: time.Now, saved: map[string]bool{}}
	if err := l.openUsage(); err != nil {
		return nil, fmt.Errorf("usage: %w", err)
	}
	notes, err := openPrivate(filepath.Join(stateDir, FeedbackFile))
	if err != nil {
		l.usage.Close()
		return nil, fmt.Errorf("usage: %w", err)
	}
	l.notes = notes
	return l, nil
}

func (l *Log) openUsage() error {
	f, err := openPrivate(filepath.Join(l.dir, File))
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	l.usage, l.size = f, info.Size()
	return nil
}

// openPrivate opens a file for appending, 0600 even if it was there already.
func openPrivate(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// usageLine is one line of usage.jsonl: the app's event as it sent it, when
// the server got it, and the device.
type usageLine struct {
	Received time.Time       `json:"received"`
	Node     string          `json:"node"`
	Event    json.RawMessage `json:"event"`
}

// Events appends what the app on node reports, one line each. One that
// isn't a JSON object, or is too big, is left out; events past MaxEvents are too.
func (l *Log) Events(node string, events []json.RawMessage) error {
	if len(events) > MaxEvents {
		events = events[:MaxEvents]
	}
	var out []byte
	at := l.now().UTC()
	for _, e := range events {
		if len(e) == 0 || e[0] != '{' || len(e) > MaxEvent {
			continue
		}
		line, err := json.Marshal(usageLine{Received: at, Node: node, Event: e})
		if err != nil {
			return fmt.Errorf("usage: %w", err)
		}
		out = append(append(out, line...), '\n')
	}
	if len(out) == 0 {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.size > 0 && l.size+int64(len(out)) > l.max {
		if err := l.rotate(); err != nil {
			return fmt.Errorf("usage: %w", err)
		}
	}
	n, err := l.usage.Write(out)
	l.size += int64(n)
	if err != nil {
		return fmt.Errorf("usage: %w", err)
	}
	return nil
}

// rotate moves usage.jsonl over OldFile and starts a new one. The old
// handle is closed only once the new one is open, so a failure leaves a log
// that still writes. Callers hold l.mu.
func (l *Log) rotate() error {
	err := os.Rename(filepath.Join(l.dir, File), filepath.Join(l.dir, OldFile))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	old := l.usage
	if err := l.openUsage(); err != nil {
		return err
	}
	return old.Close()
}

// Note is one piece of feedback: the app's id for it (the same when it is
// sent again), when it was written, and Context, what was on screen then.
type Note struct {
	ID      string          `json:"id"`
	At      string          `json:"at"`
	Text    string          `json:"text"`
	Context json.RawMessage `json:"context,omitempty"`
}

type noteLine struct {
	Received time.Time `json:"received"`
	Node     string    `json:"node"`
	Note
}

// Feedback appends a note, once: the app sends one again when it can't tell
// that it arrived. The caller has checked its size.
func (l *Log) Feedback(node string, n Note) error {
	line, err := json.Marshal(noteLine{Received: l.now().UTC(), Node: node, Note: n})
	if err != nil {
		return fmt.Errorf("usage: %w", err)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.saved[n.ID] {
		return nil
	}
	if _, err := l.notes.Write(append(line, '\n')); err != nil {
		return fmt.Errorf("usage: %w", err)
	}
	l.saved[n.ID] = true
	return nil
}

// Close closes both files.
func (l *Log) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return errors.Join(l.usage.Close(), l.notes.Close())
}
