package admin

import (
	"errors"
	"net/http"

	"github.com/mxpv/podsync/pkg/builder"
)

var errMissingURL = errors.New("url is required")

// feedURLCheck is the result of checking a source URL the way a feed update would parse it.
type feedURLCheck struct {
	Valid    bool   `json:"valid"`
	Provider string `json:"provider,omitempty"`
	// Kind is what the URL points to: a channel, playlist, user or group.
	Kind  string `json:"kind,omitempty"`
	Error string `json:"error,omitempty"`
}

// handleCheckFeedURL tells whether a URL is one Podsync can build a feed from. It only parses the
// URL; it makes no request to the provider.
func (s *Server) handleCheckFeedURL(w http.ResponseWriter, r *http.Request) {
	link := r.URL.Query().Get("url")
	if link == "" {
		writeError(w, http.StatusBadRequest, errMissingURL, nil, nil)
		return
	}
	info, err := builder.ParseURL(link)
	if err != nil {
		writeJSON(w, feedURLCheck{Error: err.Error()})
		return
	}
	writeJSON(w, feedURLCheck{Valid: true, Provider: string(info.Provider), Kind: string(info.LinkType)})
}
