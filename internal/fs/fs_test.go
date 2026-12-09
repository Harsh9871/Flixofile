package fs

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func openTestStore(t *testing.T, readOnly bool) (*Store, string) {
	t.Helper()
	rootDir := t.TempDir()
	store, err := Open(rootDir, readOnly)
	if err != nil {
		t.Fatalf("Open(%q) failed: %v", rootDir, err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store, rootDir
}

func TestListAndSorting(t *testing.T) {
	store, rootDir := openTestStore(t, false)

	if err := os.WriteFile(filepath.Join(rootDir, "zebra.txt"), []byte("z"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootDir, "alpha.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(rootDir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}

	entries, err := store.List("")
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}
	if len(entries) != 3 {
		t.Fatalf("len(entries) = %d, want 3", len(entries))
	}
	if entries[0].Name != "docs" || !entries[0].IsDir {
		t.Errorf("entries[0] = %+v, want dir 'docs'", entries[0])
	}
	if entries[1].Name != "alpha.txt" || entries[2].Name != "zebra.txt" {
		t.Errorf("unexpected file order: %+v", entries)
	}
}

func TestPathTraversalRejected(t *testing.T) {
	store, _ := openTestStore(t, false)

	badPaths := []string{
		"../etc/passwd",
		"/../../etc/passwd",
		"sub/../../outside",
		"bad\x00name",
		`bad\name`,
	}

	for _, p := range badPaths {
		if _, err := store.Stat(p); !errors.Is(err, ErrInvalidPath) {
			t.Errorf("Stat(%q) err = %v, want ErrInvalidPath", p, err)
		}
		if _, _, err := store.ReadBytes(p, 1024); !errors.Is(err, ErrInvalidPath) {
			t.Errorf("ReadBytes(%q) err = %v, want ErrInvalidPath", p, err)
		}
		if err := store.WriteAtomic(p, strings.NewReader("x"), 1024); !errors.Is(err, ErrInvalidPath) {
			t.Errorf("WriteAtomic(%q) err = %v, want ErrInvalidPath", p, err)
		}
	}
}

func TestSymlinkEscapeBlocked(t *testing.T) {
	store, rootDir := openTestStore(t, false)

	outsideDir := t.TempDir()
	outsideFile := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("top-secret"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(outsideFile, filepath.Join(rootDir, "escape-abs")); err != nil {
		t.Fatal(err)
	}
	relTarget, err := filepath.Rel(rootDir, outsideFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(relTarget, filepath.Join(rootDir, "escape-rel")); err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"escape-abs", "escape-rel"} {
		if _, err := store.Stat(name); err == nil {
			t.Errorf("Stat(%q) unexpectedly succeeded for escaping symlink", name)
		}
		if _, _, err := store.ReadBytes(name, 1024); err == nil {
			t.Errorf("ReadBytes(%q) unexpectedly succeeded for escaping symlink", name)
		}
		if err := store.WriteAtomic(name, strings.NewReader("overwrite"), 1024); err == nil {
			t.Errorf("WriteAtomic(%q) unexpectedly succeeded on symlink", name)
		}
	}

	entries, err := store.List(".")
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("escaping symlinks should be excluded from List, got %+v", entries)
	}
}

func TestSpecialFilesDenied(t *testing.T) {
	store, rootDir := openTestStore(t, false)

	fifoPath := filepath.Join(rootDir, "pipe.fifo")
	if err := syscall.Mkfifo(fifoPath, 0o600); err != nil {
		t.Fatalf("Mkfifo failed: %v", err)
	}

	if _, err := store.Stat("pipe.fifo"); !errors.Is(err, ErrSpecialFile) {
		t.Errorf("Stat(fifo) err = %v, want ErrSpecialFile", err)
	}
	if _, _, err := store.OpenForRead("pipe.fifo"); !errors.Is(err, ErrSpecialFile) {
		t.Errorf("OpenForRead(fifo) err = %v, want ErrSpecialFile", err)
	}
	if err := store.WriteAtomic("pipe.fifo", strings.NewReader("data"), 1024); !errors.Is(err, ErrSpecialFile) {
		t.Errorf("WriteAtomic(fifo) err = %v, want ErrSpecialFile", err)
	}
	if err := store.Rename("pipe.fifo", "pipe2.fifo"); !errors.Is(err, ErrSpecialFile) {
		t.Errorf("Rename(fifo) err = %v, want ErrSpecialFile", err)
	}
	if err := store.Delete("pipe.fifo"); !errors.Is(err, ErrSpecialFile) {
		t.Errorf("Delete(fifo) err = %v, want ErrSpecialFile", err)
	}

	entries, err := store.List(".")
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("special files should be excluded from List, got %+v", entries)
	}
}

func TestWriteAtomicAndSizeLimit(t *testing.T) {
	store, rootDir := openTestStore(t, false)

	if err := store.WriteAtomic("notes.txt", strings.NewReader("v1"), 1024); err != nil {
		t.Fatalf("initial WriteAtomic failed: %v", err)
	}

	// Oversized write must fail and leave original file intact without temp leftovers.
	tooBig := bytes.Repeat([]byte("a"), 20)
	if err := store.WriteAtomic("notes.txt", bytes.NewReader(tooBig), 10); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("oversized WriteAtomic err = %v, want ErrTooLarge", err)
	}

	data, _, err := store.ReadBytes("notes.txt", 1024)
	if err != nil {
		t.Fatalf("ReadBytes failed: %v", err)
	}
	if string(data) != "v1" {
		t.Errorf("file content = %q, want %q", string(data), "v1")
	}

	rawEntries, err := os.ReadDir(rootDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(rawEntries) != 1 {
		t.Errorf("expected no leftover temp files, found %d entries", len(rawEntries))
	}
}

func TestCreateMkdirRenameDeleteAndSearch(t *testing.T) {
	store, _ := openTestStore(t, false)

	if err := store.Mkdir("projects"); err != nil {
		t.Fatalf("Mkdir failed: %v", err)
	}
	if err := store.CreateFile("projects/Dockerfile"); err != nil {
		t.Fatalf("CreateFile failed: %v", err)
	}
	if err := store.CreateFile("projects/Dockerfile"); !errors.Is(err, ErrAlreadyExists) {
		t.Errorf("duplicate CreateFile err = %v, want ErrAlreadyExists", err)
	}
	if err := store.WriteAtomic("projects/Dockerfile", strings.NewReader("FROM alpine:3.20\n"), 1024); err != nil {
		t.Fatalf("WriteAtomic failed: %v", err)
	}

	if err := store.Rename("projects/Dockerfile", "projects/Dockerfile.prod"); err != nil {
		t.Fatalf("Rename failed: %v", err)
	}

	results, err := store.Search("docker", 10)
	if err != nil {
		t.Fatalf("Search failed: %v", err)
	}
	if len(results) != 1 || results[0].Path != "projects/Dockerfile.prod" {
		t.Errorf("Search results = %+v, want projects/Dockerfile.prod", results)
	}

	if err := store.Delete("."); !errors.Is(err, ErrRootProtected) {
		t.Errorf("Delete('.') err = %v, want ErrRootProtected", err)
	}
	if err := store.Delete("projects"); err != nil {
		t.Fatalf("Delete('projects') failed: %v", err)
	}

	entries, err := store.List(".")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("expected empty root after Delete, got %+v", entries)
	}
}

func TestReadOnlyModeBlocksMutations(t *testing.T) {
	store, rootDir := openTestStore(t, true)

	if err := os.WriteFile(filepath.Join(rootDir, "readme.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Reads must still succeed.
	data, _, err := store.ReadBytes("readme.txt", 1024)
	if err != nil || string(data) != "hello" {
		t.Fatalf("ReadBytes in read-only mode failed: data=%q err=%v", string(data), err)
	}

	// Mutations must all return ErrReadOnly.
	if err := store.WriteAtomic("readme.txt", strings.NewReader("edit"), 1024); !errors.Is(err, ErrReadOnly) {
		t.Errorf("WriteAtomic err = %v, want ErrReadOnly", err)
	}
	if err := store.CreateFile("new.txt"); !errors.Is(err, ErrReadOnly) {
		t.Errorf("CreateFile err = %v, want ErrReadOnly", err)
	}
	if err := store.Mkdir("newdir"); !errors.Is(err, ErrReadOnly) {
		t.Errorf("Mkdir err = %v, want ErrReadOnly", err)
	}
	if err := store.Rename("readme.txt", "other.txt"); !errors.Is(err, ErrReadOnly) {
		t.Errorf("Rename err = %v, want ErrReadOnly", err)
	}
	if err := store.Delete("readme.txt"); !errors.Is(err, ErrReadOnly) {
		t.Errorf("Delete err = %v, want ErrReadOnly", err)
	}
}
