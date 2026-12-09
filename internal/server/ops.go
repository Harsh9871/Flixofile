package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path"
	"strings"

	"github.com/Harsh9871/Flixofile/internal/fs"
)

const (
	maxJSONOpBodyBytes   = 16 << 10
	maxUploadFilesPerReq = 50
	multipartOverhead    = 2 << 20
)

type createRequest struct {
	Path  string `json:"path"`
	IsDir bool   `json:"isDir"`
}

func (s *Server) handleCreate(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONOpBodyBytes)
	var req createRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON create payload")
		return
	}
	if strings.TrimSpace(req.Path) == "" {
		writeError(w, http.StatusBadRequest, "missing path")
		return
	}

	var err error
	if req.IsDir {
		err = s.store.Mkdir(req.Path)
	} else {
		err = s.store.CreateFile(req.Path)
	}
	if err != nil {
		writeFSError(w, err)
		return
	}

	entry, err := s.store.Stat(req.Path)
	if err != nil {
		writeFSError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{"entry": entry})
}

type renameRequest struct {
	OldPath string `json:"oldPath"`
	NewPath string `json:"newPath"`
}

func (s *Server) handleRename(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONOpBodyBytes)
	var req renameRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON rename payload")
		return
	}
	if strings.TrimSpace(req.OldPath) == "" || strings.TrimSpace(req.NewPath) == "" {
		writeError(w, http.StatusBadRequest, "oldPath and newPath are required")
		return
	}

	if err := s.store.Rename(req.OldPath, req.NewPath); err != nil {
		writeFSError(w, err)
		return
	}

	entry, err := s.store.Stat(req.NewPath)
	if err != nil {
		writeFSError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"entry": entry})
}

func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request) {
	relPath := strings.TrimSpace(r.URL.Query().Get("path"))
	if relPath == "" {
		writeError(w, http.StatusBadRequest, "missing path query parameter")
		return
	}

	if err := s.store.Delete(relPath); err != nil {
		writeFSError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"deleted": relPath})
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if query == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"query":   "",
			"entries": []fs.Entry{},
		})
		return
	}

	entries, err := s.store.Search(query, 100)
	if err != nil {
		writeFSError(w, err)
		return
	}
	if entries == nil {
		entries = []fs.Entry{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"query":   query,
		"entries": entries,
	})
}

func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	if s.store.ReadOnly() {
		writeError(w, http.StatusForbidden, fs.ErrReadOnly.Error())
		return
	}

	dir := strings.TrimSpace(r.URL.Query().Get("dir"))
	if dir == "" {
		dir = "."
	}
	dirEntry, err := s.store.Stat(dir)
	if err != nil {
		writeFSError(w, err)
		return
	}
	if !dirEntry.IsDir {
		writeError(w, http.StatusBadRequest, "upload target is not a directory")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, s.cfg.MaxUploadBytes+multipartOverhead)
	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "expected multipart/form-data upload")
		return
	}

	uploaded := make([]fs.Entry, 0)
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			writeFSError(w, err)
			return
		}

		rawName := part.FileName()
		if rawName == "" {
			_ = part.Close()
			continue
		}
		if len(uploaded) >= maxUploadFilesPerReq {
			_ = part.Close()
			writeError(w, http.StatusBadRequest, "too many files in single upload request")
			return
		}

		cleanName, ok := sanitizeUploadFilename(rawName)
		if !ok {
			_ = part.Close()
			writeError(w, http.StatusBadRequest, "invalid upload filename")
			return
		}

		targetPath := cleanName
		if dir != "." {
			targetPath = path.Join(dir, cleanName)
		}

		writeErr := s.store.WriteAtomic(targetPath, part, s.cfg.MaxUploadBytes)
		_ = part.Close()
		if writeErr != nil {
			writeFSError(w, writeErr)
			return
		}

		entry, err := s.store.Stat(targetPath)
		if err != nil {
			writeFSError(w, err)
			return
		}
		uploaded = append(uploaded, entry)
	}

	if len(uploaded) == 0 {
		writeError(w, http.StatusBadRequest, "no files provided in upload")
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{"uploaded": uploaded})
}

func sanitizeUploadFilename(raw string) (string, bool) {
	if strings.ContainsRune(raw, '\x00') {
		return "", false
	}
	// Normalize Windows-style separators if sent by a browser on another OS.
	normalized := strings.ReplaceAll(raw, "\\", "/")
	base := strings.TrimSpace(path.Base(normalized))
	if base == "" || base == "." || base == ".." || strings.HasPrefix(base, ".flixofile-tmp-") {
		return "", false
	}
	return base, true
}
