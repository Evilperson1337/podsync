// Package override is the manual metadata layer that sits on top of what sync stores. Sync writes
// only the synced layer (feeds and episodes in Badger). Overrides live in the management store, one
// per field, and win on every read: RSS, OPML and the admin API all show the effective value, which
// is the override when there is one and the synced value otherwise. Clearing an override needs no
// restore step, because the synced value underneath was never changed. See decision 0016.
package override

import (
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pkg/errors"

	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/model"
)

// Field is a metadata field that can be overridden.
type Field string

const (
	FieldTitle       Field = "title"
	FieldDescription Field = "description"
	FieldArtwork     Field = "artwork"
	FieldAuthor      Field = "author"
	// FieldOrder is an episode's position in the feed, as a positive integer. Feeds have no order.
	FieldOrder Field = "order"
)

// SourceSystem is the source of an override that no person set.
const SourceSystem = "system"

// OrderSource is the model.Episode.OrderSource of an episode whose order is overridden.
const OrderSource = "override"

// Target is what an override applies to: a feed, or one episode of it.
type Target struct {
	FeedID string `json:"feed_id"`
	// EpisodeID is empty for the feed itself.
	EpisodeID string `json:"episode_id"`
}

// IsFeed reports whether the target is the feed rather than one of its episodes.
func (t Target) IsFeed() bool { return t.EpisodeID == "" }

// Override is one manual value for one field of a feed or episode.
type Override struct {
	Target
	Field Field
	Value string
	// Source is who set it: a user name, or SourceSystem.
	Source string
	SetAt  time.Time
}

// rule is what a field accepts, and where.
type rule struct {
	feed, episode bool
	maxRunes      int
	multiline     bool
	check         func(string) error
}

var rules = map[Field]rule{
	FieldTitle:       {feed: true, episode: true, maxRunes: 512},
	FieldDescription: {feed: true, episode: true, maxRunes: 20000, multiline: true},
	FieldArtwork:     {feed: true, episode: true, maxRunes: 2048, check: checkArtwork},
	FieldAuthor:      {feed: true, episode: true, maxRunes: 256},
	FieldOrder:       {episode: true, maxRunes: 7, check: checkOrder},
}

// Fields lists every field, in a fixed order.
var Fields = []Field{FieldTitle, FieldDescription, FieldArtwork, FieldAuthor, FieldOrder}

// ErrInvalid wraps every reason Parse refuses a value.
var ErrInvalid = errors.New("invalid override")

// ValidField reports whether field can be set on target.
func ValidField(target Target, field Field) bool {
	r, ok := rules[field]
	return ok && ((target.IsFeed() && r.feed) || (!target.IsFeed() && r.episode))
}

// Parse checks a requested override at the API boundary and returns the field and the value to
// store. Leading and trailing white space is dropped. An empty value is refused: clearing is a
// separate action.
func Parse(target Target, field, value string) (Field, string, error) {
	f := Field(field)
	r, known := rules[f]
	if !known {
		return "", "", errors.Wrapf(ErrInvalid, "%q is not a field that can be overridden", field)
	}
	if target.IsFeed() && !r.feed {
		return "", "", errors.Wrapf(ErrInvalid, "%s can be overridden only for an episode", f)
	}
	if !target.IsFeed() && !r.episode {
		return "", "", errors.Wrapf(ErrInvalid, "%s can be overridden only for a feed", f)
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return "", "", errors.Wrap(ErrInvalid, "the value is empty; clear the override instead")
	}
	if !utf8.ValidString(value) {
		return "", "", errors.Wrap(ErrInvalid, "the value is not valid UTF-8")
	}
	if n := utf8.RuneCountInString(value); n > r.maxRunes {
		return "", "", errors.Wrapf(ErrInvalid, "the value is %d characters; %s allows %d", n, f, r.maxRunes)
	}
	for _, c := range value {
		// XML 1.0 cannot carry other control characters, so they would break the RSS document.
		if c < 0x20 && (!r.multiline || c != '\n' && c != '\r' && c != '\t') || c == 0x7f || c == 0xfffe || c == 0xffff {
			return "", "", errors.Wrapf(ErrInvalid, "the value contains a control character (U+%04X)", c)
		}
	}
	if r.check != nil {
		if err := r.check(value); err != nil {
			return "", "", errors.Wrap(ErrInvalid, err.Error())
		}
	}
	return f, value, nil
}

// checkArtwork accepts an absolute http or https address. The admin server fetches artwork through
// its guarded client when it serves it; this refuses at once what that client would refuse anyway,
// and addresses with credentials, which would end up in the public RSS document.
func checkArtwork(value string) error {
	u, err := url.Parse(value)
	if err != nil {
		return errors.New("the artwork is not a valid address")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return errors.New("the artwork address must start with http:// or https://")
	}
	if u.Hostname() == "" {
		return errors.New("the artwork address has no host")
	}
	if u.User != nil {
		return errors.New("the artwork address must not contain a user name or password")
	}
	if ip := net.ParseIP(u.Hostname()); ip != nil && (ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified()) {
		return errors.New("the artwork address points at a link-local, multicast or unspecified address")
	}
	return nil
}

func checkOrder(value string) error {
	n, err := strconv.Atoi(value)
	if err != nil || n < 1 || n > 1_000_000 {
		return errors.New("the order must be a whole number from 1 to 1000000")
	}
	return nil
}

// Set is every override of one feed, indexed for applying.
type Set struct {
	feed     map[Field]string
	episodes map[string]map[Field]string
}

// NewSet indexes one feed's overrides.
func NewSet(overrides []Override) Set {
	s := Set{feed: map[Field]string{}, episodes: map[string]map[Field]string{}}
	for _, o := range overrides {
		if o.IsFeed() {
			s.feed[o.Field] = o.Value
			continue
		}
		if s.episodes[o.EpisodeID] == nil {
			s.episodes[o.EpisodeID] = map[Field]string{}
		}
		s.episodes[o.EpisodeID][o.Field] = o.Value
	}
	return s
}

// Empty reports whether the set overrides nothing.
func (s Set) Empty() bool { return len(s.feed) == 0 && len(s.episodes) == 0 }

// Apply returns copies of a feed's stored state and configuration with the overrides applied. It
// never changes its arguments, so the synced layer cannot pick up an override by accident. A
// feed-level override replaces both the synced value and the configured custom value (custom.title
// and the like), because those come before it in the reads. stored may be nil, for a feed that
// never synced; the result then is nil too.
func (s Set) Apply(stored *model.Feed, cfg *feed.Config) (*model.Feed, *feed.Config) {
	if s.Empty() {
		return stored, cfg
	}
	var custom feed.Custom
	if cfg != nil {
		copied := *cfg
		cfg = &copied
		custom = cfg.Custom
	}
	var synced model.Feed
	if stored != nil {
		synced = *stored
		synced.Episodes = make([]*model.Episode, len(stored.Episodes))
		for i, episode := range stored.Episodes {
			synced.Episodes[i] = s.ApplyEpisode(episode)
		}
	}
	for f, v := range s.feed {
		switch f {
		case FieldTitle:
			custom.Title, synced.Title = v, v
		case FieldDescription:
			custom.Description, synced.Description = v, v
		case FieldArtwork:
			custom.CoverArt, synced.CoverArt = v, v
		case FieldAuthor:
			custom.Author, synced.Author = v, v
		}
	}
	if cfg != nil {
		cfg.Custom = custom
	}
	if stored != nil {
		stored = &synced
	}
	return stored, cfg
}

// ApplyEpisode returns a copy of episode with its overrides applied, or episode itself when it has
// none.
func (s Set) ApplyEpisode(episode *model.Episode) *model.Episode {
	if episode == nil {
		return nil
	}
	fields := s.episodes[episode.ID]
	if len(fields) == 0 {
		return episode
	}
	copied := *episode
	for f, v := range fields {
		switch f {
		case FieldTitle:
			copied.Title = v
		case FieldDescription:
			// The summary is shown before the description where both exist, so it goes too.
			copied.Description, copied.Summary = v, ""
		case FieldArtwork:
			copied.Thumbnail = v
		case FieldAuthor:
			copied.Author = v
		case FieldOrder:
			copied.Order, copied.OrderSource = v, OrderSource
		}
	}
	return &copied
}
