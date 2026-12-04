// SPDX-License-Identifier: AGPL-3.0-only

// Uploaded files and downloaded results (US-DBS1.4.2 AC2, AC3).
package api

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/melaio/melaio-web-db/internal/audit"
	"github.com/melaio/melaio-web-db/internal/files"
)

// sweepFiles deletes expired files every five minutes until the server stops.
func (a *API) sweepFiles() {
	t := time.NewTicker(5 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-a.stopSweep:
			return
		case now := <-t.C:
			a.files.Sweep(now)
		}
	}
}

// API-FILE-UPLOAD: POST /api/files
//
// The body is multipart/form-data with a "file" part; the answer carries the
// fileId a later import or script names (AC2). A body over MAX_UPLOAD_MB is
// refused with 413.
func (a *API) fileUpload(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	max := a.cfg.MaxUploadBytesOrDefault()
	r.Body = http.MaxBytesReader(w, r.Body, max+(1<<20))
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, "file is larger than MAX_UPLOAD_MB")
			return
		}
		writeError(w, http.StatusBadRequest, "a file upload needs multipart/form-data with a file field")
		return
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "a file upload needs a file field")
		return
	}
	defer f.Close()
	file, err := a.files.Upload(s.user.ID, hdr.Filename, f)
	if errors.Is(err, files.ErrTooLarge) {
		writeError(w, http.StatusRequestEntityTooLarge, "file is larger than MAX_UPLOAD_MB")
		return
	}
	if err != nil {
		a.internal(w, "store upload", err)
		return
	}
	if rec, ok := audit.From(r.Context()); ok {
		rec.SetDB("", "", "upload", "", "-- uploaded "+file.Name+" ("+strconv.FormatInt(file.Size, 10)+" bytes)")
	}
	writeJSON(w, http.StatusCreated, map[string]any{"fileId": file.ID, "file": file})
}

// API-FILE-DOWNLOAD: GET /api/files/{id}
//
// Only the user who created the file may download it; another user's or an
// expired id answers 404 (AC3).
func (a *API) fileDownload(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	fh, f, err := a.files.Open(s.user.ID, r.PathValue("id"))
	if errors.Is(err, files.ErrNotFound) {
		writeError(w, http.StatusNotFound, "file not found")
		return
	}
	if err != nil {
		a.internal(w, "open file", err)
		return
	}
	defer fh.Close()
	name := strings.ReplaceAll(f.Name, "\"", "_")
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", "attachment; filename=\""+name+"\"")
	w.Header().Set("Content-Length", strconv.FormatInt(f.Size, 10))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, fh)
	if rec, ok := audit.From(r.Context()); ok {
		rec.SetDB("", "", "download", "", "-- downloaded "+f.Name+" ("+strconv.FormatInt(f.Size, 10)+" bytes)")
	}
}
