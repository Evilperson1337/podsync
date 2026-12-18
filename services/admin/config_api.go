package admin

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/pkg/errors"
	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/pkg/redact"
)

// ConfigStore reads, validates and saves the configuration. The podsync command implements it; it
// works on raw documents, and the admin server masks secrets on the way out.
type ConfigStore interface {
	Load() (ConfigSnapshot, error)
	Validate(document map[string]interface{}) (Validation, error)
	Save(document map[string]interface{}, version string, user string) (SaveResult, error)
	Backups() ([]Backup, error)
	Restore(name string, version string, user string) (SaveResult, error)
	// Render serializes a document in the configuration file's format, without writing it.
	Render(document map[string]interface{}) ([]byte, error)
	// Parse reads configuration file content in the configuration file's format.
	Parse(content []byte) (map[string]interface{}, error)
}

var (
	// ErrConflict means the configuration changed since the editor loaded it.
	ErrConflict = errors.New("the configuration was changed since it was loaded")
	// ErrInvalid means a submitted configuration failed validation; nothing was written.
	ErrInvalid = errors.New("the configuration is not valid")
	// ErrBackupNotFound means a restore named a backup that does not exist.
	ErrBackupNotFound = errors.New("backup not found")
)

// ConfigSnapshot is the configuration as the editor sees it.
type ConfigSnapshot struct {
	Path    string `json:"path"`
	Format  string `json:"format"`
	Version string `json:"version"`
	// Document is the configuration as nested values (before environment overrides and defaults):
	// the configuration file's deployment settings and secret references, with the management
	// settings from the management store.
	Document map[string]interface{} `json:"document"`
	// Tiers names the owner of each configuration path; the longest listed prefix wins.
	Tiers []SettingTier `json:"tiers"`
	// EnvOverrides lists options set by environment variables, which win over the file.
	EnvOverrides []EnvOverride `json:"env_overrides"`
	// PendingRestart lists sections whose saved changes take effect after a restart.
	PendingRestart []string `json:"pending_restart"`
}

// Setting tiers (docs/wayfinder/tickets/0008-configuration-ownership.md).
const (
	// TierManagement settings are saved to the management store.
	TierManagement = "management"
	// TierSecret settings are references to credentials, saved to the configuration file.
	TierSecret = "secret"
	// TierDeployment settings come from the configuration file or environment and are read-only here.
	TierDeployment = "deployment"
)

// SettingTier assigns a configuration path, and everything below it, to an owner.
type SettingTier struct {
	Path []string `json:"path"`
	Tier string   `json:"tier"`
}

// EnvOverride is an option set from the environment.
type EnvOverride struct {
	Path     []string `json:"path"`
	Variable string   `json:"variable"`
}

// ValidationIssue is one problem in a candidate configuration. Path points at the option it
// concerns (list indexes as decimal strings) and is empty for problems not tied to one option.
type ValidationIssue struct {
	Path    []string `json:"path,omitempty"`
	Message string   `json:"message"`
}

// Issue creates a ValidationIssue.
func Issue(message string, path ...string) ValidationIssue {
	return ValidationIssue{Path: path, Message: message}
}

// Validation is the result of checking a candidate configuration.
type Validation struct {
	Valid  bool              `json:"valid"`
	Errors []ValidationIssue `json:"errors,omitempty"`
	// RestartRequired lists sections that would change but only take effect after a restart.
	RestartRequired []string `json:"restart_required,omitempty"`
	// Preview is the file that would be written.
	Preview string `json:"preview,omitempty"`
}

// SaveResult reports a successful save or restore.
type SaveResult struct {
	Version        string    `json:"version"`
	Backup         string    `json:"backup,omitempty"`
	SavedAt        time.Time `json:"saved_at"`
	FeedsAdded     []string  `json:"feeds_added,omitempty"`
	FeedsUpdated   []string  `json:"feeds_updated,omitempty"`
	FeedsRemoved   []string  `json:"feeds_removed,omitempty"`
	PendingRestart []string  `json:"pending_restart,omitempty"`
	// ReloadError is set when the file was written but applying it failed partially.
	ReloadError string     `json:"reload_error,omitempty"`
	Validation  Validation `json:"validation"`
}

// Backup is a previous version of the configuration file.
type Backup struct {
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
	Size      int64     `json:"size"`
}

// maxRequestBody bounds editor requests.
const maxRequestBody = 4 << 20

type documentRequest struct {
	Document map[string]interface{} `json:"document"`
	Version  string                 `json:"version"`
}

type restoreRequest struct {
	Version string `json:"version"`
}

type passwordRequest struct {
	Password string `json:"password"`
}

type errorResponse struct {
	Error      string          `json:"error"`
	Validation *Validation     `json:"validation,omitempty"`
	Current    *ConfigSnapshot `json:"current,omitempty"`
}

func (s *Server) registerConfigRoutes(mux *routeMux) {
	mux.HandleFunc("GET /api/config", s.handleGetConfig)
	mux.HandleFunc("POST /api/config/validate", s.handleValidateConfig)
	mux.HandleFunc("PUT /api/config", s.handleSaveConfig)
	mux.HandleFunc("GET /api/config/backups", s.handleBackups)
	mux.HandleFunc("POST /api/config/backups/{name}/restore", s.handleRestore)
	mux.HandleFunc("POST /api/password-hash", s.handlePasswordHash)
	mux.HandleFunc("GET /api/config/export", s.handleExportConfig)
	mux.HandleFunc("POST /api/config/import", s.handleImportConfig)
}

// handleExportConfig downloads the configuration file with every secret replaced by the unchanged
// placeholder, so an export can be shared or archived and re-imported here without exposing keys.
func (s *Server) handleExportConfig(w http.ResponseWriter, r *http.Request) {
	snapshot, err := s.opts.Store.Load()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err, nil, nil)
		return
	}
	data, err := s.opts.Store.Render(s.maskSnapshot(snapshot).Document)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err, nil, nil)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", "podsync-config."+snapshot.Format))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
	log.WithField("user", UserFromContext(r.Context())).Info("configuration exported via the admin interface (secrets redacted)")
}

type importRequest struct {
	Content string `json:"content"`
}

type importResponse struct {
	Document map[string]interface{} `json:"document"`
	// SecretsIgnored counts redacted secrets in the file that had no existing value to keep.
	SecretsIgnored int `json:"secrets_ignored"`
}

// handleImportConfig parses an uploaded configuration file and returns it for review in the editor.
// Nothing is written: the user checks and saves it like any other edit. Secrets in the file are
// loaded as they are; redacted ones (from an export) keep the current value, if there is one.
func (s *Server) handleImportConfig(w http.ResponseWriter, r *http.Request) {
	var request importRequest
	if err := decodeRequest(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, err, nil, nil)
		return
	}
	if strings.TrimSpace(request.Content) == "" {
		writeError(w, http.StatusBadRequest, errors.New("the file is empty"), nil, nil)
		return
	}
	parsed, err := s.opts.Store.Parse([]byte(request.Content))
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, s.sanitizeError(err), nil, nil)
		return
	}
	current, err := s.opts.Store.Load()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err, nil, nil)
		return
	}
	validation, err := s.opts.Store.Validate(parsed)
	if err != nil {
		writeError(w, http.StatusInternalServerError, s.sanitizeError(err, parsed, current.Document), nil, nil)
		return
	}
	if !validation.Valid && len(validation.Errors) > 0 {
		validation = s.sanitizeValidation(validation, parsed, current.Document)
		writeError(w, http.StatusUnprocessableEntity, ErrInvalid, &validation, nil)
		return
	}
	document, ignored := sanitizeImport(parsed, s.opts.Schema, current.Document)
	masked, _ := MaskSecrets(document, s.opts.Schema).(map[string]interface{})
	writeJSON(w, importResponse{Document: masked, SecretsIgnored: ignored})
}

func (s *Server) handleGetConfig(w http.ResponseWriter, _ *http.Request) {
	snapshot, err := s.opts.Store.Load()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err, nil, nil)
		return
	}
	masked := s.maskSnapshot(snapshot)
	writeJSON(w, masked)
}

func (s *Server) maskSnapshot(snapshot ConfigSnapshot) ConfigSnapshot {
	snapshot.Document, _ = MaskSecrets(snapshot.Document, s.opts.Schema).(map[string]interface{})
	return snapshot
}

// submittedDocument decodes a request and restores masked secrets from the current file.
func (s *Server) submittedDocument(w http.ResponseWriter, r *http.Request) (documentRequest, bool) {
	var request documentRequest
	if err := decodeRequest(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, err, nil, nil)
		return request, false
	}
	if request.Document == nil {
		writeError(w, http.StatusBadRequest, errors.New("document is required"), nil, nil)
		return request, false
	}
	current, err := s.opts.Store.Load()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err, nil, nil)
		return request, false
	}
	restored, err := RestoreSecrets(request.Document, current.Document, nil)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err, nil, nil)
		return request, false
	}
	request.Document = restored.(map[string]interface{})
	return request, true
}

func (s *Server) handleValidateConfig(w http.ResponseWriter, r *http.Request) {
	request, ok := s.submittedDocument(w, r)
	if !ok {
		return
	}
	validation, err := s.opts.Store.Validate(request.Document)
	if err != nil {
		writeError(w, http.StatusInternalServerError, s.sanitizeError(err, request.Document), nil, nil)
		return
	}
	validation = s.sanitizeValidation(validation, request.Document)
	writeJSON(w, validation)
}

func (s *Server) handleSaveConfig(w http.ResponseWriter, r *http.Request) {
	request, ok := s.submittedDocument(w, r)
	if !ok {
		return
	}
	user := UserFromContext(r.Context())
	result, err := s.opts.Store.Save(request.Document, request.Version, user)
	s.writeSaveResult(w, result, err, "save", request.Document)
}

func (s *Server) handleBackups(w http.ResponseWriter, _ *http.Request) {
	backups, err := s.opts.Store.Backups()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err, nil, nil)
		return
	}
	if backups == nil {
		backups = []Backup{}
	}
	writeJSON(w, backups)
}

func (s *Server) handleRestore(w http.ResponseWriter, r *http.Request) {
	var request restoreRequest
	if err := decodeRequest(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, err, nil, nil)
		return
	}
	user := UserFromContext(r.Context())
	result, err := s.opts.Store.Restore(r.PathValue("name"), request.Version, user)
	s.writeSaveResult(w, result, err, "restore")
}

func (s *Server) writeSaveResult(w http.ResponseWriter, result SaveResult, err error, action string, documents ...map[string]interface{}) {
	switch {
	case err == nil:
		result.Validation = s.sanitizeValidation(result.Validation, documents...)
		result.ReloadError = s.sanitizeText(result.ReloadError, documents...)
		writeJSON(w, result)
	case errors.Is(err, ErrConflict):
		var current *ConfigSnapshot
		if snapshot, loadErr := s.opts.Store.Load(); loadErr == nil {
			masked := s.maskSnapshot(snapshot)
			current = &masked
		}
		writeError(w, http.StatusConflict, err, nil, current)
	case errors.Is(err, ErrInvalid):
		validation := s.sanitizeValidation(result.Validation, documents...)
		writeError(w, http.StatusUnprocessableEntity, err, &validation, nil)
	case errors.Is(err, ErrBackupNotFound):
		writeError(w, http.StatusNotFound, err, nil, nil)
	default:
		log.WithError(err).Errorf("admin: configuration %s failed", action)
		writeError(w, http.StatusInternalServerError, s.sanitizeError(err, documents...), nil, nil)
	}
}

// sanitizeValidation makes a validation result safe to return: its preview is rendered from a
// masked copy of the document, and messages cannot echo a secret value.
func (s *Server) sanitizeValidation(validation Validation, documents ...map[string]interface{}) Validation {
	if validation.Preview != "" {
		validation.Preview = ""
		if len(documents) > 0 && documents[0] != nil {
			if masked, ok := MaskSecrets(documents[0], s.opts.Schema).(map[string]interface{}); ok {
				if data, err := s.opts.Store.Render(masked); err == nil {
					validation.Preview = string(data)
				}
			}
		}
	}
	for i := range validation.Errors {
		validation.Errors[i].Message = s.sanitizeText(validation.Errors[i].Message, documents...)
	}
	return validation
}

func (s *Server) sanitizeText(text string, documents ...map[string]interface{}) string {
	if text == "" {
		return text
	}
	text = redact.Text(text)
	return RedactSecretValues(text, s.opts.Schema, documents...)
}

func (s *Server) sanitizeError(err error, documents ...map[string]interface{}) error {
	if err == nil {
		return nil
	}
	text := s.sanitizeText(err.Error(), documents...)
	if text == err.Error() {
		return err
	}
	return errors.New(text)
}

func (s *Server) handlePasswordHash(w http.ResponseWriter, r *http.Request) {
	var request passwordRequest
	if err := decodeRequest(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, err, nil, nil)
		return
	}
	hash, err := HashPassword(request.Password)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err, nil, nil)
		return
	}
	writeJSON(w, map[string]string{"hash": hash})
}

// decodeRequest reads a bounded JSON body, keeping numbers exact.
func decodeRequest(r *http.Request, into interface{}) error {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxRequestBody+1))
	if err != nil {
		return errors.Wrap(err, "failed to read request")
	}
	if len(body) > maxRequestBody {
		return errors.New("request is too large")
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	if err := decoder.Decode(into); err != nil {
		return errors.Wrap(err, "invalid JSON")
	}
	return nil
}

func writeError(w http.ResponseWriter, status int, err error, validation *Validation, current *ConfigSnapshot) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(errorResponse{Error: err.Error(), Validation: validation, Current: current})
}
