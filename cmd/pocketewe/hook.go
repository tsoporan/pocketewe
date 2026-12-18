package main

import (
	"context"
	"errors"
	"io"
	"log"
	"os"
	"sync"
	"time"

	"github.com/tsoporan/pocketewe/internal/harness"
	"github.com/tsoporan/pocketewe/internal/hook"
	"github.com/tsoporan/pocketewe/internal/hub"
	"github.com/tsoporan/pocketewe/internal/transcript"
)

// hookReaders read each agent kind's own hook input.
var hookReaders = map[string]func([]byte) (harness.Ask, bool){"claude": transcript.ClaudeAsk}

// maxHookInput bounds a hook's input.
const maxHookInput = 4 << 20

// runHook is what the integration's script runs: it passes one hook event on
// to the running pocketewe. The agent runs it at a prompt, so it says nothing
// and never fails, whatever happens.
func runHook(_ context.Context, args []string, _ io.Writer) error {
	at := time.Now()
	pane, socket := os.Getenv("HERDR_PANE_ID"), os.Getenv("HERDR_SOCKET_PATH")
	if len(args) != 1 || hookReaders[args[0]] == nil || pane == "" || socket == "" {
		return nil
	}
	b, err := io.ReadAll(io.LimitReader(os.Stdin, maxHookInput))
	if err != nil {
		return nil
	}
	if ask, ok := hookReaders[args[0]](b); ok {
		ask.At = at.UTC()
		_ = hook.Send(socket, hook.Message{Pane: pane, Kind: args[0], Ask: ask}) // no pocketewe: nothing to do
	}
	return nil
}

// listenHooks takes the integration's reports for the herdr at herdrSocket
// until ctx is done. Without them the app still works, less surely.
func listenHooks(ctx context.Context, herdrSocket string, h *hub.Hub) {
	l, err := hook.Listen(herdrSocket)
	if err != nil {
		if errors.Is(err, hook.ErrTaken) {
			log.Printf("%v; this one reads who asks from the sessions' records", err)
		} else {
			log.Printf("no reports from agents' hooks: %v", err)
		}
		return
	}
	var first sync.Map // by kind
	go hook.Serve(ctx, l, func(m hook.Message) {
		if _, seen := first.LoadOrStore(m.Kind, true); !seen {
			// The one sign that an installed integration works.
			log.Printf("%s's hook reports who asks (first from %s)", m.Kind, m.Pane)
		}
		h.Asked(m.Pane, m.Kind, m.Ask)
	})
}
