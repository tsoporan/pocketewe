package server

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"github.com/tsoporan/pocketewe/internal/shipped"
)

// shippedError is GET /api/shipped's reply when the feed can't be shown.
type shippedError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Error codes for GET /api/shipped.
const (
	CodeFeedDown    = "feed_down"
	CodeFeedInvalid = "feed_invalid"
)

// shippedHTTP is GET /api/shipped: the --shipped-feed, read now and checked
// (internal/shipped). Read-only, for any viewer; sameSite wraps it.
func shippedHTTP(feed *shipped.Client) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := viewerFrom(r.Context()); !ok { // authenticate runs first; this only guards against miswiring
			refuse(w)
			return
		}
		f, err := feed.Fetch(r.Context())
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		var body any = f
		if err != nil {
			log.Printf("server: shipped feed: %v", err)
			e := shippedError{Code: CodeFeedDown, Message: "Can't reach the feed at " + feed.Host() + "."}
			if errors.Is(err, shipped.ErrInvalid) {
				e = shippedError{Code: CodeFeedInvalid, Message: "The feed at " + feed.Host() + " answered with something that isn't a Shipped feed."}
			}
			body = e
			w.WriteHeader(http.StatusBadGateway)
		}
		if err := json.NewEncoder(w).Encode(body); err != nil {
			log.Printf("server: shipped response: %v", err)
		}
	}
}
