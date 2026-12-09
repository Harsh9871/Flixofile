package server

import (
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"path"
	"strings"

	"github.com/Harsh9871/Flixofile/internal/preview"
)

const (
	sniffSampleBytes = 4096
	maxTextEditBytes = 5 << 20 // 5 MiB cap for in-browser Monaco editing
)

func (s *Server) handleGetFile(w http.ResponseWriter, r *http.Request) {
	relPath := strings.TrimSpace(r.URL.Query().Get("path"))
	if relPath == "" {
		writeError(w, http.StatusBadRequest, "missing path query parameter")
		return
	}

	f, entry, err := s.store.OpenForRead(relPath)
	if err != nil {
		writeFSError(w, err)
		return
	}
	defer f.Close()

	sample := make([]byte, sniffSampleBytes)
	n, err := io.ReadFull(f, sample)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		writeError(w, http.StatusInternalServerError, "failed to read file")
		return
	}
	sample = sample[:n]

	info := preview.Inspect(entry.Name, sample)
	if info.Kind != preview.KindText {
		writeJSON(w, http.StatusOK, map[string]any{
			"path":     entry.Path,
			"name":     entry.Name,
			"size":     entry.Size,
			"modTime":  entry.ModTime,
			"kind":     info.Kind,
			"mimeType": info.MimeType,
			"editable": false,
		})
		return
	}

	if entry.Size > maxTextEditBytes {
		writeJSON(w, http.StatusOK, map[string]any{
			"path":              entry.Path,
			"name":              entry.Name,
			"size":              entry.Size,
			"modTime":           entry.ModTime,
			"kind":              preview.KindBinary,
			"mimeType":          info.MimeType,
			"editable":          false,
			"tooLargeForEditor": true,
		})
		return
	}

	remainingLimit := maxTextEditBytes - int64(len(sample)) + 1
	rest, err := io.ReadAll(io.LimitReader(f, remainingLimit))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read file")
		return
	}

	full := make([]byte, 0, len(sample)+len(rest))
	full = append(full, sample...)
	full = append(full, rest...)

	if int64(len(full)) > maxTextEditBytes {
		writeJSON(w, http.StatusOK, map[string]any{
			"path":              entry.Path,
			"name":              entry.Name,
			"size":              entry.Size,
			"modTime":           entry.ModTime,
			"kind":              preview.KindBinary,
			"mimeType":          info.MimeType,
			"editable":          false,
			"tooLargeForEditor": true,
		})
		return
	}

	// Re-check the entire file so a text prefix followed by binary data isn't treated as UTF-8 text.
	if !preview.IsTextContent(full, false) {
		writeJSON(w, http.StatusOK, map[string]any{
			"path":     entry.Path,
			"name":     entry.Name,
			"size":     entry.Size,
			"modTime":  entry.ModTime,
			"kind":     preview.KindBinary,
			"mimeType": "application/octet-stream",
			"editable": false,
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"path":     entry.Path,
		"name":     entry.Name,
		"size":     entry.Size,
		"modTime":  entry.ModTime,
		"kind":     preview.KindText,
		"language": info.Language,
		"mimeType": info.MimeType,
		"editable": !s.store.ReadOnly(),
		"content":  string(full),
	})
}

type saveFileRequest struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

func (s *Server) handleSaveFile(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxTextEditBytes+(64<<10))
	var req saveFileRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON save payload")
		return
	}
	if strings.TrimSpace(req.Path) == "" {
		writeError(w, http.StatusBadRequest, "missing file path")
		return
	}

	if err := s.store.WriteAtomic(req.Path, strings.NewReader(req.Content), maxTextEditBytes); err != nil {
		writeFSError(w, err)
		return
	}

	entry, err := s.store.Stat(req.Path)
	if err != nil {
		writeFSError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"saved": true,
		"entry": entry,
	})
}

func (s *Server) handleDownload(w http.ResponseWriter, r *http.Request) {
	relPath := strings.TrimSpace(r.URL.Query().Get("path"))
	if relPath == "" {
		writeError(w, http.StatusBadRequest, "missing path query parameter")
		return
	}

	f, entry, err := s.store.OpenForRead(relPath)
	if err != nil {
		writeFSError(w, err)
		return
	}
	defer f.Close()

	disposition := mime.FormatMediaType("attachment", map[string]string{
		"filename": path.Base(entry.Name),
	})
	if disposition == "" {
		disposition = "attachment"
	}

	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeContent(w, r, entry.Name, entry.ModTime, f)
}

func (s *Server) handleRawPreview(w http.ResponseWriter, r *http.Request) {
	relPath := strings.TrimSpace(r.URL.Query().Get("path"))
	if relPath == "" {
		writeError(w, http.StatusBadRequest, "missing path query parameter")
		return
	}

	f, entry, err := s.store.OpenForRead(relPath)
	if err != nil {
		writeFSError(w, err)
		return
	}
	defer f.Close()

	sample := make([]byte, sniffSampleBytes)
	n, err := io.ReadFull(f, sample)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		writeError(w, http.StatusInternalServerError, "failed to inspect file")
		return
	}
	info := preview.Inspect(entry.Name, sample[:n])
	if info.Kind != preview.KindImage && info.Kind != preview.KindPDF {
		writeError(w, http.StatusUnsupportedMediaType, "inline preview is only supported for images and PDFs")
		return
	}

	if _, err := f.Seek(0, io.SeekStart); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to stream file")
		return
	}

	disposition := mime.FormatMediaType("inline", map[string]string{
		"filename": path.Base(entry.Name),
	})
	if disposition != "" {
		w.Header().Set("Content-Disposition", disposition)
	}
	w.Header().Set("Content-Type", info.MimeType)
	// Restrict active content execution for embedded previews (e.g., PDFs).
	w.Header().Set("Content-Security-Policy", "default-src 'none'; object-src 'self'")
	// Allow same-origin iframe rendering specifically for PDF previews.
	w.Header().Set("X-Frame-Options", "SAMEORIGIN")
	http.ServeContent(w, r, entry.Name, entry.ModTime, f)
}
