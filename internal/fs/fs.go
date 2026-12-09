// Package fs provides filesystem operations strictly confined to a root directory via os.Root.
package fs

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"sort"
	"strings"
	"syscall"
	"time"
)

var (
	// ErrInvalidPath indicates a malformed path or an attempted path escape.
	ErrInvalidPath = errors.New("invalid or escaping path")
	// ErrReadOnly indicates a write operation was attempted in read-only mode.
	ErrReadOnly = errors.New("filesystem is in read-only mode")
	// ErrSpecialFile indicates access to a non-regular special file (FIFO, socket, device) was denied.
	ErrSpecialFile = errors.New("access to special files is denied")
	// ErrIsDir indicates a file-only operation targeted a directory.
	ErrIsDir = errors.New("target is a directory")
	// ErrAlreadyExists indicates the destination path already exists.
	ErrAlreadyExists = errors.New("target already exists")
	// ErrRootProtected indicates an operation tried to modify or delete the root directory itself.
	ErrRootProtected = errors.New("cannot modify or delete root directory")
	// ErrTooLarge indicates content exceeded the configured size limit.
	ErrTooLarge = errors.New("content exceeds maximum allowed size")
)

const tempFilePrefix = ".flixofile-tmp-"

// Entry describes a file or directory inside the confined root.
type Entry struct {
	Name    string    `json:"name"`
	Path    string    `json:"path"`
	IsDir   bool      `json:"isDir"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"modTime"`
}

// Store exposes confined filesystem operations backed by os.Root.
type Store struct {
	rootDir  string
	root     *os.Root
	readOnly bool
}

// Open opens rootDir as an os.Root and returns a confined Store.
func Open(rootDir string, readOnly bool) (*Store, error) {
	r, err := os.OpenRoot(rootDir)
	if err != nil {
		return nil, fmt.Errorf("open root %q: %w", rootDir, err)
	}
	return &Store{
		rootDir:  rootDir,
		root:     r,
		readOnly: readOnly,
	}, nil
}

// Close releases the underlying os.Root file descriptor.
func (s *Store) Close() error {
	if s.root == nil {
		return nil
	}
	return s.root.Close()
}

// RootDir returns the configured root directory path.
func (s *Store) RootDir() string {
	return s.rootDir
}

// ReadOnly reports whether mutating operations are disabled.
func (s *Store) ReadOnly() bool {
	return s.readOnly
}

// List returns sorted directory entries for relDir ("." or "" for root).
// Special files and symlinks escaping the root are excluded.
func (s *Store) List(relDir string) ([]Entry, error) {
	rel, err := normalizeRelPath(relDir)
	if err != nil {
		return nil, err
	}

	info, err := s.root.Stat(rel)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, ErrInvalidPath
	}

	dir, err := s.root.Open(rel)
	if err != nil {
		return nil, err
	}
	defer dir.Close()

	dirEntries, err := dir.ReadDir(-1)
	if err != nil {
		return nil, err
	}

	entries := make([]Entry, 0, len(dirEntries))
	for _, de := range dirEntries {
		name := de.Name()
		if strings.HasPrefix(name, tempFilePrefix) {
			continue
		}

		childRel := name
		if rel != "." {
			childRel = path.Join(rel, name)
		}

		entryInfo, err := s.statAllowed(childRel)
		if err != nil {
			// Skip special files, broken symlinks, and symlinks pointing outside root.
			continue
		}

		entries = append(entries, toEntry(name, childRel, entryInfo))
	}

	sortEntries(entries)
	return entries, nil
}

// Stat returns metadata for a file or directory inside the root.
func (s *Store) Stat(relPath string) (Entry, error) {
	rel, err := normalizeRelPath(relPath)
	if err != nil {
		return Entry{}, err
	}

	info, err := s.statAllowed(rel)
	if err != nil {
		return Entry{}, err
	}

	name := info.Name()
	if rel == "." {
		name = "."
	}
	return toEntry(name, rel, info), nil
}

// OpenForRead opens a regular file inside the root for reading without blocking on FIFOs.
func (s *Store) OpenForRead(relPath string) (*os.File, Entry, error) {
	rel, err := normalizeRelPath(relPath)
	if err != nil {
		return nil, Entry{}, err
	}
	if rel == "." {
		return nil, Entry{}, ErrIsDir
	}

	info, err := s.statAllowed(rel)
	if err != nil {
		return nil, Entry{}, err
	}
	if info.IsDir() {
		return nil, Entry{}, ErrIsDir
	}

	f, err := s.root.OpenFile(rel, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, Entry{}, err
	}

	// Re-verify file type on the opened descriptor to prevent TOCTOU races.
	fInfo, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, Entry{}, err
	}
	if fInfo.IsDir() {
		f.Close()
		return nil, Entry{}, ErrIsDir
	}
	if !fInfo.Mode().IsRegular() {
		f.Close()
		return nil, Entry{}, ErrSpecialFile
	}

	return f, toEntry(path.Base(rel), rel, fInfo), nil
}

// ReadBytes reads up to maxBytes from a regular file inside the root.
// If maxBytes > 0 and the file exceeds maxBytes, ErrTooLarge is returned.
func (s *Store) ReadBytes(relPath string, maxBytes int64) ([]byte, Entry, error) {
	f, entry, err := s.OpenForRead(relPath)
	if err != nil {
		return nil, Entry{}, err
	}
	defer f.Close()

	if maxBytes > 0 && entry.Size > maxBytes {
		return nil, Entry{}, ErrTooLarge
	}

	if maxBytes <= 0 {
		data, err := io.ReadAll(f)
		return data, entry, err
	}

	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, Entry{}, err
	}
	if int64(len(data)) > maxBytes {
		return nil, Entry{}, ErrTooLarge
	}
	return data, entry, nil
}

// WriteAtomic writes r to relPath atomically via a temporary file in the same directory.
func (s *Store) WriteAtomic(relPath string, r io.Reader, maxBytes int64) error {
	if s.readOnly {
		return ErrReadOnly
	}

	rel, err := normalizeRelPath(relPath)
	if err != nil {
		return err
	}
	if rel == "." {
		return ErrIsDir
	}

	perm, err := s.prepareWriteTarget(rel)
	if err != nil {
		return err
	}

	tmpRel, err := randomTempPath(path.Dir(rel))
	if err != nil {
		return err
	}

	tmpFile, err := s.root.OpenFile(tmpRel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}

	cleanup := true
	defer func() {
		if cleanup {
			_ = tmpFile.Close()
			_ = s.root.Remove(tmpRel)
		}
	}()

	if err := copyBounded(tmpFile, r, maxBytes); err != nil {
		return err
	}
	if err := tmpFile.Sync(); err != nil {
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}
	if err := s.root.Rename(tmpRel, rel); err != nil {
		return err
	}

	cleanup = false
	return nil
}

// CreateFile creates a new empty regular file at relPath, failing if it already exists.
func (s *Store) CreateFile(relPath string) error {
	if s.readOnly {
		return ErrReadOnly
	}

	rel, err := normalizeRelPath(relPath)
	if err != nil {
		return err
	}
	if rel == "." {
		return ErrIsDir
	}

	f, err := s.root.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return ErrAlreadyExists
		}
		return err
	}
	return f.Close()
}

// Mkdir creates a new directory at relPath inside the root.
func (s *Store) Mkdir(relPath string) error {
	if s.readOnly {
		return ErrReadOnly
	}

	rel, err := normalizeRelPath(relPath)
	if err != nil {
		return err
	}
	if rel == "." {
		return ErrRootProtected
	}

	if err := s.root.Mkdir(rel, 0o755); err != nil {
		if errors.Is(err, os.ErrExist) {
			return ErrAlreadyExists
		}
		return err
	}
	return nil
}

// Rename renames or moves an entry within the root without overwriting an existing destination.
func (s *Store) Rename(oldRelPath, newRelPath string) error {
	if s.readOnly {
		return ErrReadOnly
	}

	oldRel, err := normalizeRelPath(oldRelPath)
	if err != nil {
		return err
	}
	newRel, err := normalizeRelPath(newRelPath)
	if err != nil {
		return err
	}
	if oldRel == "." || newRel == "." {
		return ErrRootProtected
	}

	info, err := s.root.Lstat(oldRel)
	if err != nil {
		return err
	}
	if isSpecialMode(info.Mode()) {
		return ErrSpecialFile
	}

	if _, err := s.root.Lstat(newRel); err == nil {
		return ErrAlreadyExists
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	return s.root.Rename(oldRel, newRel)
}

// Delete removes a file or directory (recursively) inside the root.
func (s *Store) Delete(relPath string) error {
	if s.readOnly {
		return ErrReadOnly
	}

	rel, err := normalizeRelPath(relPath)
	if err != nil {
		return err
	}
	if rel == "." {
		return ErrRootProtected
	}

	info, err := s.root.Lstat(rel)
	if err != nil {
		return err
	}
	if isSpecialMode(info.Mode()) {
		return ErrSpecialFile
	}

	return s.root.RemoveAll(rel)
}

// Search performs a case-insensitive filename/folder-name search inside the root.
func (s *Store) Search(query string, limit int) ([]Entry, error) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 100
	}

	var results []Entry
	err := fs.WalkDir(s.root.FS(), ".", func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			// Skip unreadable or escaping entries rather than aborting the search.
			return nil
		}
		if p == "." {
			return nil
		}
		if strings.HasPrefix(d.Name(), tempFilePrefix) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}

		info, err := s.statAllowed(p)
		if err != nil {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}

		if strings.Contains(strings.ToLower(d.Name()), q) {
			results = append(results, toEntry(d.Name(), p, info))
			if len(results) >= limit {
				return fs.SkipAll
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	sortEntries(results)
	return results, nil
}

func (s *Store) statAllowed(rel string) (os.FileInfo, error) {
	info, err := s.root.Stat(rel)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return nil, ErrSpecialFile
	}
	return info, nil
}

func (s *Store) prepareWriteTarget(rel string) (os.FileMode, error) {
	info, err := s.root.Lstat(rel)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0o644, nil
		}
		return 0, err
	}
	if info.IsDir() {
		return 0, ErrIsDir
	}
	if !info.Mode().IsRegular() {
		return 0, ErrSpecialFile
	}
	return info.Mode().Perm(), nil
}

func normalizeRelPath(raw string) (string, error) {
	if strings.ContainsRune(raw, '\x00') || strings.ContainsRune(raw, '\\') {
		return "", ErrInvalidPath
	}

	trimmed := strings.TrimSpace(raw)
	trimmed = strings.TrimPrefix(trimmed, "/")
	if trimmed == "" || trimmed == "." {
		return ".", nil
	}

	cleaned := path.Clean(trimmed)
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", ErrInvalidPath
	}
	return cleaned, nil
}

func isSpecialMode(mode os.FileMode) bool {
	return !mode.IsDir() && !mode.IsRegular() && (mode&os.ModeSymlink == 0)
}

func toEntry(name, relPath string, info os.FileInfo) Entry {
	size := info.Size()
	if info.IsDir() {
		size = 0
	}
	return Entry{
		Name:    name,
		Path:    relPath,
		IsDir:   info.IsDir(),
		Size:    size,
		ModTime: info.ModTime(),
	}
}

func sortEntries(entries []Entry) {
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		li, lj := strings.ToLower(entries[i].Name), strings.ToLower(entries[j].Name)
		if li != lj {
			return li < lj
		}
		return entries[i].Name < entries[j].Name
	})
}

func randomTempPath(dir string) (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate temp filename: %w", err)
	}
	name := tempFilePrefix + hex.EncodeToString(b[:])
	if dir == "." {
		return name, nil
	}
	return path.Join(dir, name), nil
}

func copyBounded(dst io.Writer, src io.Reader, maxBytes int64) error {
	if maxBytes <= 0 {
		_, err := io.Copy(dst, src)
		return err
	}
	n, err := io.Copy(dst, io.LimitReader(src, maxBytes+1))
	if err != nil {
		return err
	}
	if n > maxBytes {
		return ErrTooLarge
	}
	return nil
}
