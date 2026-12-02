package server

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"slices"

	"github.com/tsoporan/herdr-pocket/internal/audit"
	"github.com/tsoporan/herdr-pocket/internal/upload"
)

// uploadResponse is POST /api/upload's reply: the saved image's path, or
// why not. Code is an ack error code.
type uploadResponse struct {
	OK      bool   `json:"ok"`
	Path    string `json:"path,omitempty"`
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
}

// uploadHTTP is POST /api/upload?pane_id=…: one image, the raw bytes, for
// the app to put in that agent's prompt by its path. Only a controller of a
// server that isn't read-only may, as for a prompt. Audited with the image's
// size and hash.
func (s *wsHandler) uploadHTTP(w http.ResponseWriter, r *http.Request) {
	who, ok := viewerFrom(r.Context())
	if !ok { // authenticate runs first; this only guards against miswiring
		refuse(w)
		return
	}
	if !s.requests.begin() {
		writeUpload(w, "", fail(CodeHerdrError, "the server is stopping"))
		return
	}
	defer s.requests.end()
	paneID := r.URL.Query().Get("pane_id")
	path, data, e := s.saveUpload(w, r, who, paneID)
	result := "ok"
	if e != nil {
		result = e.Code
		log.Printf("server: upload for %s: %s", paneID, e.Code)
	}
	entry := audit.Entry{Login: who.peer.Login, Node: who.peer.Node, Method: "upload", PaneID: paneID, Result: result}
	if err := s.audit.Record(entry, data); err != nil {
		log.Printf("server: audit: %v", err)
	}
	writeUpload(w, path, e)
}

// saveUpload checks a POST /api/upload and saves its image. data is what was
// read of the body, for the audit line.
func (s *wsHandler) saveUpload(w http.ResponseWriter, r *http.Request, who viewer, paneID string) (path string, data []byte, e *AckError) {
	// Only the app itself, as for POST /api/answer.
	if r.Header.Get("Sec-Fetch-Site") != "same-origin" || !slices.Contains(s.origins, r.Header.Get("Origin")) {
		return "", nil, fail(CodeForbidden, "cross-site request refused")
	}
	// An image type, which a form can't send cross-site without a preflight.
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || (mt != "image/png" && mt != "image/jpeg") {
		return "", nil, fail(CodeInvalidRequest, "want image/png or image/jpeg")
	}
	if who.role != Controller {
		return "", nil, fail(CodeForbidden, "view only")
	}
	if s.input == nil {
		return "", nil, fail(CodeReadOnly, "this server is read-only")
	}
	if s.uploads == nil {
		return "", nil, fail(CodeInvalidRequest, "images are off")
	}
	if !s.hub.Has(paneID) {
		return "", nil, fail(CodeNotFound, "no agent %q", paneID)
	}
	data, err = io.ReadAll(http.MaxBytesReader(w, r.Body, upload.MaxBytes))
	if err != nil {
		if _, big := errors.AsType[*http.MaxBytesError](err); big {
			return "", nil, fail(CodeTooLong, "the image is over 10 MB")
		}
		return "", nil, fail(CodeInvalidRequest, "the image didn't arrive whole")
	}
	path, err = s.uploads.Save(data)
	if errors.Is(err, upload.ErrNotImage) {
		return "", data, fail(CodeInvalidRequest, "%v", err)
	}
	if err != nil {
		log.Printf("server: %v", err)
		return "", data, fail(CodeUploadFailed, "the image couldn't be saved")
	}
	return path, data, nil
}

func writeUpload(w http.ResponseWriter, path string, e *AckError) {
	res := uploadResponse{OK: e == nil, Path: path}
	status := http.StatusOK
	if e != nil {
		res.Code, res.Message = e.Code, e.Message
		switch e.Code {
		case CodeTooLong:
			status = http.StatusRequestEntityTooLarge
		case CodeUploadFailed, CodeHerdrError:
			status = http.StatusServiceUnavailable
		default:
			status = answerStatus(e)
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(res); err != nil {
		log.Printf("server: upload response: %v", err)
	}
}
