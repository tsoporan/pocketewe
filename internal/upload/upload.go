// Package upload keeps the images the app sends for an agent to look at.
//
// The phone can't put an image into a terminal, so the app uploads it here
// and adds the saved file's path to the prompt; the agent reads the file.
// The app redraws each image before sending it, which drops its metadata
// (a photo's location) and applies its rotation; this package checks only
// that what arrives is a PNG or JPEG of sane size. Files are kept for a week.
package upload

import (
	"bytes"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // registers the JPEG decoder for DecodeConfig
	_ "image/png"  // and the PNG one
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// MaxBytes bounds one image. The app sends a phone screenshot or a photo
// redrawn at most MaxSide on its long edge, well under this.
const MaxBytes = 10 << 20

// MaxSide bounds an image's width and height, checked from its header
// before anything else reads it.
const MaxSide = 8192

// Keep is how long an image is kept. The path stays in the agent's session
// after the file is gone; by then the agent has read it.
const Keep = 7 * 24 * time.Hour

// ErrNotImage is an upload that isn't a PNG or JPEG, or is too big.
var ErrNotImage = errors.New("not a PNG or JPEG image of at most 8192×8192")

// Store saves images in one folder.
type Store struct {
	dir string
	now func() time.Time
}

// Open makes dir (0700) if needed, removes the images past Keep, and
// returns the store.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("upload: %w", err)
	}
	// MkdirAll leaves an existing folder's mode alone.
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, fmt.Errorf("upload: %w", err)
	}
	s := &Store{dir: dir, now: time.Now}
	s.Sweep()
	return s, nil
}

// Save checks that data is a PNG or JPEG no larger than MaxSide each way,
// writes it under a random name (0600), and returns its absolute path. The
// file appears whole: it is written aside and renamed into place.
func (s *Store) Save(data []byte) (string, error) {
	var ext string
	switch http.DetectContentType(data) {
	case "image/png":
		ext = ".png"
	case "image/jpeg":
		ext = ".jpg"
	default:
		return "", ErrNotImage
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > MaxSide || cfg.Height > MaxSide {
		return "", ErrNotImage
	}
	s.Sweep()
	name, err := randomName()
	if err != nil {
		return "", fmt.Errorf("upload: %w", err)
	}
	f, err := os.CreateTemp(s.dir, ".part-*") // 0600
	if err != nil {
		return "", fmt.Errorf("upload: %w", err)
	}
	tmp := f.Name()
	_, werr := f.Write(data)
	cerr := f.Close()
	if err := errors.Join(werr, cerr); err != nil {
		os.Remove(tmp)
		return "", fmt.Errorf("upload: %w", err)
	}
	path := filepath.Join(s.dir, name+ext)
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return "", fmt.Errorf("upload: %w", err)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("upload: %w", err)
	}
	return abs, nil
}

// Sweep removes the files older than Keep, and any write left half done.
// It runs on Open and on every Save; a failure only leaves a file longer.
func (s *Store) Sweep() {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return
	}
	cutoff := s.now().Add(-Keep)
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		stale := info.ModTime().Before(cutoff)
		if strings.HasPrefix(e.Name(), ".part-") {
			stale = info.ModTime().Before(s.now().Add(-time.Hour))
		}
		if stale {
			os.Remove(filepath.Join(s.dir, e.Name()))
		}
	}
}

// randomName is 80 random bits, lower-case base32: unguessable, and nothing
// in it needs quoting in a prompt.
func randomName() (string, error) {
	b := make([]byte, 10)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b)), nil
}
