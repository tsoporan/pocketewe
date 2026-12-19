package hub

import "time"

// SetNow replaces the hub's clock. Call it before Start.
func (h *Hub) SetNow(now func() time.Time) { h.now = now }
