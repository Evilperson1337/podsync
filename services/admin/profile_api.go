package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/pkg/apierror"
	"github.com/mxpv/podsync/pkg/mgmtstore"
)

// AudioProfiles stores named audio processing profiles and which profile each feed copied.
type AudioProfiles interface {
	AudioProfiles(context.Context) ([]mgmtstore.AudioProfile, error)
	AudioProfile(context.Context, int64) (mgmtstore.AudioProfile, error)
	CreateAudioProfile(context.Context, string, []byte) (mgmtstore.AudioProfile, error)
	UpdateAudioProfile(context.Context, int64, int64, string, []byte) (mgmtstore.AudioProfile, error)
	DeleteAudioProfile(context.Context, int64) error
	FeedProfile(context.Context, string) (mgmtstore.FeedProfile, bool, error)
	RecordFeedProfile(context.Context, string, mgmtstore.AudioProfile) error
}

func (s *Server) registerProfileRoutes(mux *routeMux) {
	mux.HandleFunc("GET /api/v1/profiles", s.handleListProfiles)
	mux.HandleFunc("POST /api/v1/profiles", s.handleCreateProfile)
	mux.HandleFunc("PUT /api/v1/profiles/{profile}", s.handleUpdateProfile)
	mux.HandleFunc("DELETE /api/v1/profiles/{profile}", s.handleDeleteProfile)
	mux.HandleFunc("GET /api/v1/feeds/{id}/profile", s.handleFeedProfile)
	mux.HandleFunc("GET /api/v1/feeds/{id}/profile-preview", s.handleProfilePreview)
	mux.HandleFunc("POST /api/v1/feeds/{id}/profile", s.handleCopyProfile)
}

type profileView struct {
	ID        int64           `json:"id"`
	Name      string          `json:"name"`
	Revision  int64           `json:"revision"`
	UpdatedAt string          `json:"updated_at"`
	Settings  json.RawMessage `json:"settings"`
}

func profileViewOf(p mgmtstore.AudioProfile) profileView {
	return profileView{ID: p.ID, Name: p.Name, Revision: p.Revision, UpdatedAt: p.UpdatedAt, Settings: p.Settings}
}

type feedProfileView struct {
	ProfileID       int64  `json:"profile_id"`
	ProfileName     string `json:"profile_name"`
	CopiedRevision  int64  `json:"copied_revision"`
	ProfileRevision int64  `json:"profile_revision"`
	CopiedAt        string `json:"copied_at"`
}

// ProfilePreview is what copying a profile into a feed would change, before anything is saved.
type ProfilePreview struct {
	FeedID  string          `json:"feed_id"`
	Profile profileView     `json:"profile"`
	Changes []ProfileChange `json:"changes"`
	Token   string          `json:"token"`
}

var errProfileNotFound = &apierror.Error{Kind: apierror.KindNotFound, Message: "Audio profile not found."}

func writeProfileError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, mgmtstore.ErrProfileNotFound):
		apierror.Write(w, r, errProfileNotFound)
	case errors.Is(err, mgmtstore.ErrProfileExists):
		apierror.Write(w, r, apierror.Invalid("Another profile has that name.", map[string]string{"name": "already used"}))
	case errors.Is(err, mgmtstore.ErrProfileChanged):
		apierror.Write(w, r, apierror.Conflict("The profile changed since it was loaded. Reload it and try again.", ""))
	default:
		apierror.Write(w, r, err)
	}
}

func profileID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("profile"), 10, 64)
	if err != nil {
		apierror.Write(w, r, errProfileNotFound)
		return 0, false
	}
	return id, true
}

// profileRequest reads a profile's name and settings, refusing settings a feed would not accept.
func profileRequest(w http.ResponseWriter, r *http.Request, revision *int64) (string, []byte, bool) {
	var req struct {
		Name     string         `json:"name"`
		Settings map[string]any `json:"settings"`
		Revision *json.Number   `json:"revision"`
	}
	if err := decodeRequest(r, &req); err != nil {
		apierror.Write(w, r, apierror.Invalid("The request body is not valid JSON.", nil))
		return "", nil, false
	}
	problems := map[string]string{}
	name := strings.TrimSpace(req.Name)
	if name == "" || len(name) > 100 {
		problems["name"] = "use 1 to 100 characters"
	}
	if revision != nil {
		if req.Revision == nil {
			problems["revision"] = "required"
		} else if n, err := req.Revision.Int64(); err != nil {
			problems["revision"] = "must be a whole number"
		} else {
			*revision = n
		}
	}
	settings, invalid := parseProfileSettings(req.Settings)
	for field, message := range invalid {
		problems["settings."+field] = message
	}
	if len(problems) > 0 {
		apierror.Write(w, r, apierror.Invalid("The profile is not valid.", problems))
		return "", nil, false
	}
	data, err := json.Marshal(settings)
	if err != nil {
		apierror.Write(w, r, err)
		return "", nil, false
	}
	return name, data, true
}

func (s *Server) handleListProfiles(w http.ResponseWriter, r *http.Request) {
	profiles, err := s.opts.Profiles.AudioProfiles(r.Context())
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	views := make([]profileView, 0, len(profiles))
	for _, p := range profiles {
		views = append(views, profileViewOf(p))
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"profiles": views})
}

func (s *Server) handleCreateProfile(w http.ResponseWriter, r *http.Request) {
	name, settings, ok := profileRequest(w, r, nil)
	if !ok {
		return
	}
	profile, err := s.opts.Profiles.CreateAudioProfile(r.Context(), name, settings)
	if err != nil {
		writeProfileError(w, r, err)
		return
	}
	log.WithFields(log.Fields{"user": UserFromContext(r.Context()), "profile": profile.Name}).Info("audio profile created via the admin interface")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(profileViewOf(profile))
}

func (s *Server) handleUpdateProfile(w http.ResponseWriter, r *http.Request) {
	id, ok := profileID(w, r)
	if !ok {
		return
	}
	var revision int64
	name, settings, ok := profileRequest(w, r, &revision)
	if !ok {
		return
	}
	profile, err := s.opts.Profiles.UpdateAudioProfile(r.Context(), id, revision, name, settings)
	if err != nil {
		writeProfileError(w, r, err)
		return
	}
	log.WithFields(log.Fields{"user": UserFromContext(r.Context()), "profile": profile.Name}).Info("audio profile edited via the admin interface; feeds that copied it are unchanged")
	writeJSON(w, profileViewOf(profile))
}

func (s *Server) handleDeleteProfile(w http.ResponseWriter, r *http.Request) {
	id, ok := profileID(w, r)
	if !ok {
		return
	}
	if err := s.opts.Profiles.DeleteAudioProfile(r.Context(), id); err != nil {
		writeProfileError(w, r, err)
		return
	}
	log.WithFields(log.Fields{"user": UserFromContext(r.Context()), "profile_id": id}).Info("audio profile deleted via the admin interface")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleFeedProfile(w http.ResponseWriter, r *http.Request) {
	feedID := r.PathValue("id")
	if _, _, err := s.feedTable(feedID); err != nil {
		apierror.Write(w, r, err)
		return
	}
	provenance, ok, err := s.opts.Profiles.FeedProfile(r.Context(), feedID)
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if !ok {
		writeJSON(w, map[string]any{"profile": nil})
		return
	}
	writeJSON(w, map[string]any{"profile": feedProfileView{
		ProfileID: provenance.ProfileID, ProfileName: provenance.ProfileName, CopiedRevision: provenance.CopiedRevision,
		ProfileRevision: provenance.ProfileRevision, CopiedAt: provenance.CopiedAt,
	}})
}

// feedTable loads the configuration as the editor sees it, as JSON would give it, and returns it
// with the feed's table inside it.
func (s *Server) feedTable(feedID string) (ConfigSnapshot, map[string]any, error) {
	snapshot, err := s.opts.Store.Load()
	if err != nil {
		return ConfigSnapshot{}, nil, err
	}
	data, err := json.Marshal(snapshot.Document)
	if err != nil {
		return ConfigSnapshot{}, nil, err
	}
	var document map[string]any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&document); err != nil {
		return ConfigSnapshot{}, nil, err
	}
	feeds, _ := document["feeds"].(map[string]any)
	table, ok := feeds[feedID].(map[string]any)
	if !ok {
		return ConfigSnapshot{}, nil, &apierror.Error{Kind: apierror.KindNotFound, Message: "Feed not found."}
	}
	snapshot.Document = document
	return snapshot, table, nil
}

// profilePlan is a copy preview with what applying it needs.
type profilePlan struct {
	preview  ProfilePreview
	snapshot ConfigSnapshot
	table    map[string]any
	settings ProfileSettings
	profile  mgmtstore.AudioProfile
}

func (s *Server) planProfileCopy(ctx context.Context, feedID string, id int64) (profilePlan, error) {
	snapshot, table, err := s.feedTable(feedID)
	if err != nil {
		return profilePlan{}, err
	}
	profile, err := s.opts.Profiles.AudioProfile(ctx, id)
	if err != nil {
		return profilePlan{}, err
	}
	settings, err := decodeProfileSettings(profile.Settings)
	if err != nil {
		return profilePlan{}, err
	}
	current := processingOf(table)
	token, err := profileToken(feedID, current, profile.ID, profile.Revision)
	if err != nil {
		return profilePlan{}, err
	}
	return profilePlan{
		preview:  ProfilePreview{FeedID: feedID, Profile: profileViewOf(profile), Changes: profileChanges(current, settings), Token: token},
		snapshot: snapshot, table: table, settings: settings, profile: profile,
	}, nil
}

func (s *Server) handleProfilePreview(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.URL.Query().Get("profile_id"), 10, 64)
	if err != nil {
		apierror.Write(w, r, apierror.Invalid("Choose a profile to preview.", map[string]string{"profile_id": "required"}))
		return
	}
	plan, err := s.planProfileCopy(r.Context(), r.PathValue("id"), id)
	if err != nil {
		writeProfileError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, plan.preview)
}

// handleCopyProfile copies a profile's settings into a feed, only if neither the feed's processing
// settings nor the profile changed since the preview the token came from.
func (s *Server) handleCopyProfile(w http.ResponseWriter, r *http.Request) {
	feedID := r.PathValue("id")
	var req struct {
		ProfileID    int64  `json:"profile_id"`
		PreviewToken string `json:"preview_token"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	if req.PreviewToken == "" {
		apierror.Write(w, r, apierror.Invalid("Preview the copy first.", map[string]string{"preview_token": "required"}))
		return
	}
	plan, err := s.planProfileCopy(r.Context(), feedID, req.ProfileID)
	if err != nil {
		writeProfileError(w, r, err)
		return
	}
	if plan.preview.Token != req.PreviewToken {
		apierror.Write(w, r, apierror.Conflict("The profile or this feed's processing settings changed since the preview. Review it again.", ""))
		return
	}
	copyProfile(plan.table, plan.settings)
	user := UserFromContext(r.Context())
	result, err := s.opts.Store.Save(plan.snapshot.Document, plan.snapshot.Version, user)
	switch {
	case errors.Is(err, ErrConflict):
		apierror.Write(w, r, apierror.Conflict("The configuration changed since the preview. Review it again.", ""))
		return
	case errors.Is(err, ErrInvalid):
		apierror.Write(w, r, copyInvalid(feedID, result.Validation))
		return
	case err != nil:
		apierror.Write(w, r, err)
		return
	}
	if err := s.opts.Profiles.RecordFeedProfile(r.Context(), feedID, plan.profile); err != nil {
		apierror.Write(w, r, err)
		return
	}
	log.WithFields(log.Fields{"user": user, "feed": feedID, "profile": plan.profile.Name, "fields": len(plan.preview.Changes)}).Info("audio profile copied into a feed via the admin interface")
	writeJSON(w, map[string]any{"copied": plan.preview.Changes, "reload_error": result.ReloadError})
}

// copyInvalid reports why the feed would not accept the profile, with each problem at its field.
func copyInvalid(feedID string, validation Validation) *apierror.Error {
	fields := map[string]string{}
	message := "This feed cannot use the profile's settings."
	for _, issue := range validation.Errors {
		path := issue.Path
		if len(path) > 2 && path[0] == "feeds" && path[1] == feedID {
			path = path[2:]
		}
		fields[strings.Join(path, ".")] = issue.Message
	}
	if len(validation.Errors) > 0 {
		message += " " + validation.Errors[0].Message
	}
	return apierror.Invalid(message, fields)
}
