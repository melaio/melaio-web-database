// SPDX-License-Identifier: AGPL-3.0-only

// Package files keeps the files a request uploads (an import, a script) and
// the files an operation writes (an export, a dump) under DATA_DIR/tmp. A file
// belongs to the user who created it, is downloaded only through its id, and
// is deleted an hour after it was written (US-DBS1.4.2 AC2, AC3).
package files

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// KindUpload marks a file the user uploaded; KindResult one the server wrote.
const (
	KindUpload = "upload"
	KindResult = "result"

	// DefaultTTL is how long a file stays downloadable (AC3).
	DefaultTTL = time.Hour
)

var (
	// ErrNotFound covers an unknown file, another user's file and an expired one.
	ErrNotFound = errors.New("file not found")
	// ErrTooLarge is an upload over the configured limit.
	ErrTooLarge = errors.New("file is larger than the upload limit")
)

// File is what the API tells the browser about a stored file.
type File struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	Kind      string `json:"kind"`
	CreatedAt int64  `json:"createdAt"`
	ExpiresAt int64  `json:"expiresAt"`
}

type entry struct {
	File
	userID string
	path   string
}

// Pending is a path reserved for a result file. Commit registers it once its
// writer finished; Discard removes it when the write failed.
type Pending struct {
	Entry  File
	Path   string
	userID string
}

// Store keeps one process's tracked files, in memory and on disk.
type Store struct {
	dir   string
	ttl   time.Duration
	max   int64
	now   func() time.Time
	mu    sync.Mutex
	files map[string]*entry
}

// New builds a store writing under dir. max is the largest upload in bytes
// (0: no limit).
func New(dir string, ttl time.Duration, max int64) *Store {
	if ttl <= 0 {
		ttl = DefaultTTL
	}
	return &Store{dir: dir, ttl: ttl, max: max, now: time.Now, files: map[string]*entry{}}
}

// Upload copies r into a new file of userID, refusing one over the limit.
func (s *Store) Upload(userID, name string, r io.Reader) (File, error) {
	p, err := s.Result(userID, name)
	if err != nil {
		return File{}, err
	}
	p.Entry.Kind = KindUpload
	f, err := os.OpenFile(p.Path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return File{}, err
	}
	var src io.Reader = r
	if s.max > 0 {
		src = io.LimitReader(r, s.max+1)
	}
	n, err := io.Copy(f, src)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(p.Path)
		return File{}, err
	}
	if s.max > 0 && n > s.max {
		_ = os.Remove(p.Path)
		return File{}, ErrTooLarge
	}
	return s.commit(p, n)
}

// Result reserves a path for a result file the caller writes; it becomes
// downloadable only after Commit.
func (s *Store) Result(userID, name string) (Pending, error) {
	id := newID()
	name = cleanName(name)
	ext := filepath.Ext(name)
	if len(ext) > 16 {
		ext = ""
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return Pending{}, err
	}
	now := s.now()
	return Pending{
		Entry:  File{ID: id, Name: name, Kind: KindResult, CreatedAt: now.UnixMilli(), ExpiresAt: now.Add(s.ttl).UnixMilli()},
		Path:   filepath.Join(s.dir, id+ext),
		userID: userID,
	}, nil
}

// Commit registers a result file that was written.
func (s *Store) Commit(p Pending) (File, error) {
	st, err := os.Stat(p.Path)
	if err != nil {
		return File{}, err
	}
	return s.commit(p, st.Size())
}

func (s *Store) commit(p Pending, size int64) (File, error) {
	p.Entry.Size = size
	e := &entry{File: p.Entry, userID: p.userID, path: p.Path}
	s.mu.Lock()
	s.files[e.ID] = e
	s.mu.Unlock()
	return e.File, nil
}

// Discard removes a reserved result file that was not committed.
func (s *Store) Discard(p Pending) { _ = os.Remove(p.Path) }

// Path is the on-disk path of a file the user owns, for a library that reads
// a path (dbc's import and script readers).
func (s *Store) Path(userID, id string) (string, File, error) {
	e, err := s.lookup(userID, id)
	if err != nil {
		return "", File{}, err
	}
	return e.path, e.File, nil
}

// Open opens a file the user owns for download.
func (s *Store) Open(userID, id string) (*os.File, File, error) {
	path, f, err := s.Path(userID, id)
	if err != nil {
		return nil, File{}, err
	}
	fh, err := os.Open(path)
	if err != nil {
		return nil, File{}, ErrNotFound
	}
	return fh, f, nil
}

func (s *Store) lookup(userID, id string) (*entry, error) {
	now := s.now()
	s.mu.Lock()
	e := s.files[id]
	if e == nil {
		s.mu.Unlock()
		return nil, ErrNotFound
	}
	if !now.Before(time.UnixMilli(e.ExpiresAt)) {
		delete(s.files, id)
		s.mu.Unlock()
		_ = os.Remove(e.path)
		return nil, ErrNotFound
	}
	if e.userID != userID {
		s.mu.Unlock()
		return nil, ErrNotFound
	}
	s.mu.Unlock()
	return e, nil
}

// Sweep deletes every file past its hour (AC3).
func (s *Store) Sweep(now time.Time) {
	s.mu.Lock()
	var dead []string
	for id, e := range s.files {
		if !now.Before(time.UnixMilli(e.ExpiresAt)) {
			dead = append(dead, e.path)
			delete(s.files, id)
		}
	}
	s.mu.Unlock()
	for _, path := range dead {
		_ = os.Remove(path)
	}
}

func cleanName(name string) string {
	name = strings.TrimSpace(filepath.Base(name))
	if name == "" || name == "." || name == ".." {
		return "file"
	}
	if len(name) > 200 {
		name = name[len(name)-200:]
	}
	return name
}

func newID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return hex.EncodeToString([]byte(time.Now().Format("150405.000000")))
	}
	return hex.EncodeToString(b)
}
