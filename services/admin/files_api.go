package admin

import (
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/pkg/errors"
	log "github.com/sirupsen/logrus"
)

// Files gives the editor access to files that configuration options refer to.
type Files interface {
	// AudiobookshelfDirectories lists podcast directories under the running podcast_root.
	AudiobookshelfDirectories() (DirectoryListing, error)
	// SignatureFiles lists signature audio files for a feed.
	SignatureFiles(feedID string) (SignatureListing, error)
	// SaveSignatureFile stores an uploaded signature file for a feed. It returns
	// ErrFileExists when the name is taken and replace is false.
	SaveSignatureFile(feedID, name string, content io.Reader, replace bool) (SignatureFile, error)
	// SaveRumbleCookiesFile validates and stores a Netscape cookies.txt for the Rumble provider.
	SaveRumbleCookiesFile(name string, content io.Reader) (RumbleCookies, error)
}

// RumbleCookies describes a stored Rumble cookies file; it never carries cookie values.
type RumbleCookies struct {
	// Path is where the file was stored, for providers.rumble.cookies_file.
	Path string `json:"path"`
	// Cookies counts the unexpired rumble.com cookies in the file; Expired those that had expired.
	Cookies int `json:"cookies"`
	Expired int `json:"expired"`
	// EarliestExpiry is when the first of those cookies expires; absent when they are all session cookies.
	EarliestExpiry *time.Time `json:"earliest_expiry,omitempty"`
}

var (
	// ErrFileExists means an upload would replace an existing file.
	ErrFileExists = errors.New("a file with this name already exists")
	// ErrInvalidFile means an upload was rejected (name, type or content).
	ErrInvalidFile = errors.New("invalid file")
	// ErrNotConfigured means a listing needs a setting that is not set.
	ErrNotConfigured = errors.New("not configured")
)

// DirectoryListing lists directories under a root.
type DirectoryListing struct {
	Root        string   `json:"root"`
	Directories []string `json:"directories"`
}

// SignatureListing lists signature files in a feed's signatures directory.
type SignatureListing struct {
	Directory string          `json:"directory"`
	Files     []SignatureFile `json:"files"`
}

// SignatureFile is a signature audio file.
type SignatureFile struct {
	Name       string    `json:"name"`
	Size       int64     `json:"size"`
	ModifiedAt time.Time `json:"modified_at"`
}

// MaxSignatureUpload bounds signature uploads; signature clips are seconds long.
const MaxSignatureUpload = 50 << 20

func (s *Server) registerFileRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/audiobookshelf/directories", s.handleAudiobookshelfDirectories)
	mux.HandleFunc("GET /api/feeds/{id}/signatures", s.handleSignatureFiles)
	mux.HandleFunc("POST /api/feeds/{id}/signatures", s.handleUploadSignature)
	mux.HandleFunc("POST /api/rumble-cookies", s.handleUploadRumbleCookies)
}

func (s *Server) handleUploadRumbleCookies(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20+1<<20)
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		writeError(w, http.StatusBadRequest, errors.Wrap(err, "upload must be multipart form data within the size limit"), nil, nil)
		return
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, errors.Wrap(err, "missing cookies.txt file"), nil, nil)
		return
	}
	defer file.Close()
	if header.Size > 2<<20 {
		writeError(w, http.StatusRequestEntityTooLarge, errors.New("cookies file must be no larger than 2 MB"), nil, nil)
		return
	}
	stored, err := s.opts.Files.SaveRumbleCookiesFile(header.Filename, file)
	if err != nil {
		writeFileError(w, err)
		return
	}
	log.WithFields(log.Fields{"size": header.Size, "user": UserFromContext(r.Context())}).Info("Rumble cookies file uploaded via the admin interface")
	writeJSON(w, stored)
}

func (s *Server) handleAudiobookshelfDirectories(w http.ResponseWriter, _ *http.Request) {
	listing, err := s.opts.Files.AudiobookshelfDirectories()
	if err != nil {
		writeFileError(w, err)
		return
	}
	writeJSON(w, listing)
}

func (s *Server) handleSignatureFiles(w http.ResponseWriter, r *http.Request) {
	listing, err := s.opts.Files.SignatureFiles(r.PathValue("id"))
	if err != nil {
		writeFileError(w, err)
		return
	}
	writeJSON(w, listing)
}

func (s *Server) handleUploadSignature(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, MaxSignatureUpload+1<<20)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		writeError(w, http.StatusBadRequest, errors.Wrap(err, "upload must be multipart form data within the size limit"), nil, nil)
		return
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, errors.Wrap(err, "missing file"), nil, nil)
		return
	}
	defer file.Close()
	if header.Size > MaxSignatureUpload {
		writeError(w, http.StatusRequestEntityTooLarge, errors.Errorf("signature files are limited to %d MB", MaxSignatureUpload>>20), nil, nil)
		return
	}

	feedID := r.PathValue("id")
	saved, err := s.opts.Files.SaveSignatureFile(feedID, header.Filename, file, r.FormValue("replace") == "true")
	if err != nil {
		writeFileError(w, err)
		return
	}
	log.WithFields(log.Fields{"feed_id": feedID, "file": saved.Name, "size": saved.Size, "user": UserFromContext(r.Context())}).Info("signature file uploaded via the admin interface")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(saved)
}

func writeFileError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, ErrFileExists):
		status = http.StatusConflict
	case errors.Is(err, ErrInvalidFile):
		status = http.StatusUnprocessableEntity
	case errors.Is(err, ErrNotConfigured):
		status = http.StatusConflict
	}
	writeError(w, status, err, nil, nil)
}
