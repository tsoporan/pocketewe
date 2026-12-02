package upload

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func pngOf(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{R: 200, A: 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestSave(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "uploads")
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("folder %v %v", info.Mode(), err)
	}
	data := pngOf(t, 390, 300)
	path, err := s.Save(data)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(path) != dir || !strings.HasSuffix(path, ".png") || strings.ContainsAny(path, " \t\"'") {
		t.Errorf("path %q", path)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("file %v %v", info.Mode(), err)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, data) {
		t.Error("contents differ")
	}
	other, err := s.Save(data)
	if err != nil || other == path {
		t.Errorf("second save %q %v", other, err)
	}

	var j bytes.Buffer
	if err := jpeg.Encode(&j, image.NewRGBA(image.Rect(0, 0, 20, 10)), nil); err != nil {
		t.Fatal(err)
	}
	if p, err := s.Save(j.Bytes()); err != nil || !strings.HasSuffix(p, ".jpg") {
		t.Errorf("jpeg %q %v", p, err)
	}
}

func TestSaveRefuses(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// A header claiming more than MaxSide is refused before any decoding.
	huge := pngOf(t, 1, 1)
	// IHDR width is bytes 16..20.
	huge[16], huge[17], huge[18], huge[19] = 0, 0, 0x30, 0x00 // 12288
	cases := map[string][]byte{
		"text":      []byte("hello, not an image"),
		"svg":       []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`),
		"gif":       []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"),
		"truncated": pngOf(t, 4, 4)[:20],
		"too wide":  huge,
		"empty":     nil,
	}
	for name, data := range cases {
		if _, err := s.Save(data); !errors.Is(err, ErrNotImage) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if entries, _ := os.ReadDir(s.dir); len(entries) != 0 {
		t.Errorf("left files: %v", entries)
	}
}

func TestSweep(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "old.png")
	fresh := filepath.Join(dir, "fresh.png")
	part := filepath.Join(dir, ".part-123")
	for _, p := range []string{old, fresh, part} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	os.Chtimes(old, now, now.Add(-Keep-time.Minute))
	os.Chtimes(fresh, now, now.Add(-Keep+time.Hour))
	os.Chtimes(part, now, now.Add(-2*time.Hour))
	if _, err := Open(dir); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]bool{old: false, fresh: true, part: false} {
		if _, err := os.Stat(p); (err == nil) != want {
			t.Errorf("%s kept=%v, want %v", filepath.Base(p), err == nil, want)
		}
	}
}
