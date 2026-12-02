package server_test

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tsoporan/herdr-pocket/internal/server"
	"github.com/tsoporan/herdr-pocket/internal/upload"
)

type uploadReply struct {
	OK   bool   `json:"ok"`
	Path string `json:"path"`
	Code string `json:"code"`
}

func screenshot(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 39, 30))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// postUpload POSTs data to /api/upload as the app would; edit changes the
// request first.
func postUpload(t *testing.T, e env, pane string, data []byte, edit func(*http.Request)) (int, uploadReply) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, e.url+"/api/upload?pane_id="+pane, bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "image/png")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.Header.Set("Origin", e.origin)
	if edit != nil {
		edit(req)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var r uploadReply
	if strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
		if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
			t.Fatal(err)
		}
	}
	return resp.StatusCode, r
}

func TestUpload(t *testing.T) {
	e := start(t)
	data := screenshot(t)
	status, r := postUpload(t, e, "w1:p1", data, nil)
	if status != http.StatusOK || !r.OK {
		t.Fatalf("%d %+v", status, r)
	}
	if filepath.Dir(r.Path) != filepath.Join(e.stateDir, "uploads") || !strings.HasSuffix(r.Path, ".png") {
		t.Errorf("path %q", r.Path)
	}
	if got, err := os.ReadFile(r.Path); err != nil || !bytes.Equal(got, data) {
		t.Errorf("saved %v", err)
	}
	// Nothing reached herdr: the path goes in the next prompt.
	if got := inputs(e.fake, "w1:p1"); len(got) != 0 {
		t.Errorf("inputs %+v", got)
	}
	lines := auditLines(t, e)
	if len(lines) != 1 {
		t.Fatalf("%d audit lines", len(lines))
	}
	if l := lines[0]; l.Method != "upload" || l.PaneID != "w1:p1" || l.Result != "ok" || l.Size != len(data) || l.Login != owner.Login {
		t.Errorf("audit %+v", l)
	}
}

func TestUploadRefused(t *testing.T) {
	e := start(t)
	data := screenshot(t)
	cases := []struct {
		name   string
		pane   string
		data   []byte
		edit   func(*http.Request)
		status int
		code   string
	}{
		{"cross-site", "w1:p1", data, func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }, http.StatusForbidden, server.CodeForbidden},
		{"other origin", "w1:p1", data, func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") }, http.StatusForbidden, server.CodeForbidden},
		{"form type", "w1:p1", data, func(r *http.Request) { r.Header.Set("Content-Type", "multipart/form-data; boundary=x") }, http.StatusBadRequest, server.CodeInvalidRequest},
		{"not an image", "w1:p1", []byte("<svg/>"), nil, http.StatusBadRequest, server.CodeInvalidRequest},
		{"no agent", "w9:p9", data, nil, http.StatusNotFound, server.CodeNotFound},
		{"too big", "w1:p1", make([]byte, upload.MaxBytes+1), nil, http.StatusRequestEntityTooLarge, server.CodeTooLong},
	}
	for _, c := range cases {
		status, r := postUpload(t, e, c.pane, c.data, c.edit)
		if status != c.status || r.OK || r.Code != c.code {
			t.Errorf("%s: %d %+v, want %d %q", c.name, status, r, c.status, c.code)
		}
	}
	e.who.set(friend, nil) // not on any list
	if status, _ := postUpload(t, e, "w1:p1", data, nil); status != http.StatusForbidden {
		t.Errorf("stranger: %d", status)
	}
	if entries, _ := os.ReadDir(filepath.Join(e.stateDir, "uploads")); len(entries) != 0 {
		t.Errorf("saved %v", entries)
	}
}

func TestUploadReaderAndReadOnly(t *testing.T) {
	e := startWith(t, options{readers: []string{friend.Login}})
	e.who.set(friend, nil)
	if status, r := postUpload(t, e, "w1:p1", screenshot(t), nil); status != http.StatusForbidden || r.Code != server.CodeForbidden {
		t.Errorf("reader: %d %+v", status, r)
	}
	ro := startWith(t, options{readOnly: true})
	if status, r := postUpload(t, ro, "w1:p1", screenshot(t), nil); status != http.StatusForbidden || r.Code != server.CodeReadOnly {
		t.Errorf("read-only: %d %+v", status, r)
	}
	off := startWith(t, options{noUploads: true})
	if status, r := postUpload(t, off, "w1:p1", screenshot(t), nil); r.OK || r.Code != server.CodeInvalidRequest {
		t.Errorf("off: %d %+v", status, r)
	}
}
