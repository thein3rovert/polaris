package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// Storage abstracts uploaded media persistence so local disk can later be
// swapped for S3 / Garage without touching handlers.
type Storage interface {
	Name() string
	Put(filename string, data []byte) error
	Serve(w http.ResponseWriter, r *http.Request, filename, contentType string) error
	Delete(filename string) error
}

type LocalStorage struct {
	dir string
}

func NewLocalStorage(dir string) (*LocalStorage, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("mkdir uploads %s: %w", dir, err)
	}
	return &LocalStorage{dir: dir}, nil
}

func (s *LocalStorage) Name() string { return "local" }

func (s *LocalStorage) safePath(filename string) (string, error) {
	clean := filepath.Base(filename)
	if clean == "." || clean == ".." || clean == "" || strings.ContainsAny(clean, `/\`) {
		return "", fmt.Errorf("invalid filename")
	}
	return filepath.Join(s.dir, clean), nil
}

func (s *LocalStorage) Put(filename string, data []byte) error {
	p, err := s.safePath(filename)
	if err != nil {
		return err
	}
	return os.WriteFile(p, data, 0o644)
}

// Serve uses http.ServeContent so browsers get full HTTP Range support
// (required for seeking/scrubbing <audio> clips).
func (s *LocalStorage) Serve(w http.ResponseWriter, r *http.Request, filename, contentType string) error {
	p, err := s.safePath(filename)
	if err != nil {
		return err
	}
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil {
		return err
	}
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	// Prevent active script execution inside uploaded SVGs if opened directly.
	if strings.Contains(strings.ToLower(contentType), "svg") {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	}
	http.ServeContent(w, r, filename, st.ModTime(), f)
	return nil
}

func (s *LocalStorage) Delete(filename string) error {
	p, err := s.safePath(filename)
	if err != nil {
		return err
	}
	err = os.Remove(p)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func readBounded(r io.Reader, maxBytes int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("file exceeds %d MB limit", maxBytes/(1024*1024))
	}
	return data, nil
}
