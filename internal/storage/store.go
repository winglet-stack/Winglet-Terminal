// Package storage persists the domain State to a single JSON file that lives
// next to the executable, so all data travels with the binary on a USB stick
// (ADR-0003). It depends on the domain package; the domain never depends on it.
package storage

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"wingletterminal/internal/domain"
)

// DataFileName is the JSON data file Winglet Terminal reads and writes. It is
// resolved relative to the executable (see DefaultPath), never the current
// working directory.
const DataFileName = "winglet-terminal-data.json"

// Store loads and saves the whole domain State to a single JSON file at a fixed
// path. The path is set once at construction; the binary always uses the same
// file, so running it twice reuses the same data.
type Store struct {
	path string
}

// NewStore returns a Store bound to an explicit data-file path. Production code
// passes DefaultPath(); tests pass a temp path.
func NewStore(path string) *Store {
	return &Store{path: path}
}

// DefaultPath resolves the data file's location next to the running executable,
// independent of the current working directory. This is what makes the data
// portable: it travels in the same directory as the binary.
func DefaultPath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("resolve executable path: %w", err)
	}
	return filepath.Join(filepath.Dir(exe), DataFileName), nil
}

// Path returns the data-file path this Store reads and writes.
func (s *Store) Path() string { return s.path }

// Load reads and decodes the State. A missing or empty file is treated as a
// fresh first run and yields an empty State (no error); the file is created on
// the next Save. A present-but-corrupt file yields a clear error rather than a
// panic.
func (s *Store) Load() (*domain.State, error) {
	data, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return domain.NewState(), nil
		}
		return nil, fmt.Errorf("read data file %q: %w", s.path, err)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return domain.NewState(), nil
	}

	var st domain.State
	if err := json.Unmarshal(data, &st); err != nil {
		return nil, fmt.Errorf("parse data file %q: %w", s.path, err)
	}
	return &st, nil
}

// Save encodes the State and writes it atomically (temp file + rename) so an
// interrupted write cannot corrupt existing data.
//
// Read-only media / non-writable location: Save does not silently fall back to
// another directory — keeping the data beside the binary is the whole point of
// portability. If the location cannot be written it returns a clear, wrapped
// error (and never panics), so the caller can surface it to the user.
func (s *Store) Save(st *domain.State) error {
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return fmt.Errorf("encode state: %w", err)
	}

	dir := filepath.Dir(s.path)
	tmp, err := os.CreateTemp(dir, ".winglet-*.tmp")
	if err != nil {
		return fmt.Errorf("data location %q is not writable (read-only media?): %w", dir, err)
	}
	tmpName := tmp.Name()
	// Best-effort cleanup if we fail before the rename; harmless after it.
	defer func() { _ = os.Remove(tmpName) }()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write data to %q: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file %q: %w", tmpName, err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("replace data file %q: %w", s.path, err)
	}
	return nil
}
