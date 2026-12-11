package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"blueprint/internal/auth"
	"blueprint/internal/parse"
	"blueprint/internal/store"
)

func (s *Server) uploadDocument(w http.ResponseWriter, r *http.Request) {
	pid, ok := pathID(w, r)
	if !ok {
		return
	}
	owner := auth.UserID(r.Context())
	if _, err := s.store.GetProject(r.Context(), owner, pid); err != nil {
		s.storeErr(w, r, err)
		return
	}
	limit := s.cfg.MaxUploadMB << 20
	r.Body = http.MaxBytesReader(w, r.Body, limit+(1<<20)) // headroom for multipart framing
	file, hdr, err := r.FormFile("file")
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeErr(w, http.StatusRequestEntityTooLarge, "too_large", "file exceeds the size limit")
			return
		}
		writeErr(w, http.StatusBadRequest, "bad_request", "multipart field \"file\" is required")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "could not read upload")
		return
	}
	if int64(len(data)) > limit {
		writeErr(w, http.StatusRequestEntityTooLarge, "too_large", "file exceeds the size limit")
		return
	}
	if len(data) == 0 {
		writeErr(w, http.StatusBadRequest, "validation", "file is empty")
		return
	}
	name := cleanFilename(hdr.Filename)
	mime, parser, err := parse.Detect(name, data)
	if err != nil {
		writeErr(w, http.StatusUnsupportedMediaType, "unsupported_type", "only pdf, docx, pptx, md and txt files are accepted")
		return
	}
	sum := sha256.Sum256(data)
	doc := store.Document{ProjectID: pid, Filename: name, Mime: mime, SizeBytes: int64(len(data)), ContentHash: hex.EncodeToString(sum[:])}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	var chunks []store.ChunkIn
	blocks, perr := parser.Parse(ctx, data)
	if perr == nil && len(blocks) == 0 {
		perr = errors.New("no text could be extracted (a scanned or image-only document needs OCR first)")
	}
	if perr != nil {
		s.log.Warn("parse failed", "project", pid, "err", perr)
		doc.Status, doc.Error = "failed", "could not read this document: "+readable(perr)
	} else {
		doc.Status = "parsed"
		for _, c := range parse.ChunkBlocks(blocks) {
			chunks = append(chunks, store.ChunkIn{Ordinal: c.Ordinal, HeadingPath: c.HeadingPath, Page: c.Page, Text: c.Text})
		}
	}
	saved, err := s.store.AddDocument(r.Context(), doc, chunks)
	if errors.Is(err, store.ErrDuplicate) {
		writeErr(w, http.StatusConflict, "duplicate_document", "this document was already uploaded to the project")
		return
	}
	if err != nil {
		s.serverErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, saved)
}

// readable keeps parser errors short and free of file paths for the user-facing message.
func readable(err error) string {
	msg := err.Error()
	if i := strings.Index(msg, ": "); i > 0 && strings.Contains(msg[:i], "pdftotext") {
		msg = "the PDF is damaged, encrypted or unsupported"
	}
	if utf8.RuneCountInString(msg) > 200 {
		msg = string([]rune(msg)[:200])
	}
	return msg
}

func cleanFilename(n string) string {
	n = filepath.Base(strings.ReplaceAll(n, "\\", "/"))
	n = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, n)
	if r := []rune(n); len(r) > 200 {
		n = string(r[len(r)-200:])
	}
	if n == "" || n == "." || n == "/" {
		return "upload"
	}
	return n
}

func (s *Server) listDocuments(w http.ResponseWriter, r *http.Request) {
	pid, ok := pathID(w, r)
	if !ok {
		return
	}
	owner := auth.UserID(r.Context())
	if _, err := s.store.GetProject(r.Context(), owner, pid); err != nil {
		s.storeErr(w, r, err)
		return
	}
	limit, after, ok := pageParams(w, r)
	if !ok {
		return
	}
	docs, err := s.store.ListDocuments(r.Context(), owner, pid, limit, after)
	if err != nil {
		s.listErr(w, r, err)
		return
	}
	writePage(w, docs, limit, func(d store.Document) string { return store.TimeKey(d.CreatedAt, d.ID) })
}

func (s *Server) deleteDocument(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.store.DeleteDocument(r.Context(), auth.UserID(r.Context()), id); err != nil {
		s.storeErr(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listChunks(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	limit, after, ok := pageParams(w, r)
	if !ok {
		return
	}
	cs, err := s.store.ListChunks(r.Context(), auth.UserID(r.Context()), id, limit, after)
	if err != nil {
		s.listErr(w, r, err)
		return
	}
	writePage(w, cs, limit, func(c store.Chunk) string { return strconv.Itoa(c.Ordinal) })
}

func (s *Server) documentContent(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	d, err := s.store.DocumentContent(r.Context(), auth.UserID(r.Context()), id)
	if err != nil {
		s.storeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}
