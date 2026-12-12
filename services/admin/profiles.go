package admin

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"slices"
	"strings"

	"github.com/pelletier/go-toml"
	"github.com/pkg/errors"

	"github.com/mxpv/podsync/pkg/feed"
)

// profileFields are the feed settings an audio profile carries, by their path in a feed's table:
// the Processing section of feed settings (services/webui/feed-settings.js).
var profileFields = []string{
	"custom.sponsorblock.enabled",
	"custom.sponsorblock.categories",
	"custom.sponsorblock.min_votes",
	"silence.enabled",
	"silence.min_seconds",
	"silence.threshold_db",
	"silence.keep_seconds",
	"signature_rules",
}

// ProfileSettings maps profile fields to values, as JSON gives them (numbers are json.Number).
// A field that is absent is unset: copying the profile removes it from the feed, so the feed
// uses Podsync's default.
type ProfileSettings map[string]any

// parseProfileSettings checks submitted settings: known fields only, with values a feed would
// accept. Signature files are checked when the profile is copied into a feed, since a relative
// file is looked up in that feed's own folder.
func parseProfileSettings(raw map[string]any) (ProfileSettings, map[string]string) {
	settings := ProfileSettings{}
	problems := map[string]string{}
	for field, value := range raw {
		switch {
		case !slices.Contains(profileFields, field):
			problems[field] = "not a processing setting"
		case value != nil:
			settings[field] = value
		}
	}
	if len(problems) > 0 {
		return nil, problems
	}
	var shape struct {
		Custom struct {
			SponsorBlock feed.SponsorBlock `toml:"sponsorblock"`
		} `toml:"custom"`
		Silence        feed.SilenceTrim     `toml:"silence"`
		SignatureRules []feed.SignatureRule `toml:"signature_rules"`
	}
	tree, err := toml.TreeFromMap(tomlValues(nested(settings)).(map[string]any))
	if err == nil {
		err = toml.NewDecoder(strings.NewReader(tree.String())).Strict(true).Decode(&shape)
	}
	if err != nil {
		return nil, map[string]string{"settings": err.Error()}
	}
	for _, category := range shape.Custom.SponsorBlock.Categories {
		if !slices.Contains(feed.ValidSponsorBlockCategories(), category) {
			problems["custom.sponsorblock.categories"] = "unknown category " + category
		}
	}
	if shape.Custom.SponsorBlock.MinVotes < 0 {
		problems["custom.sponsorblock.min_votes"] = "must not be negative"
	}
	if err := shape.Silence.Validate("silence"); err != nil {
		problems["silence"] = err.Error()
	}
	for _, rule := range shape.SignatureRules {
		if err := rule.Validate(); err != nil {
			problems["signature_rules"] = err.Error()
		}
	}
	if len(problems) > 0 {
		return nil, problems
	}
	return settings, nil
}

// decodeProfileSettings reads settings as the store holds them.
func decodeProfileSettings(data []byte) (ProfileSettings, error) {
	settings := ProfileSettings{}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	return settings, errors.Wrap(decoder.Decode(&settings), "read audio profile settings")
}

// nested turns dotted fields into the tables of a feed.
func nested(settings ProfileSettings) map[string]any {
	out := map[string]any{}
	for field, value := range settings {
		setPath(out, strings.Split(field, "."), value)
	}
	return out
}

// tomlValues converts json.Number to the int64 or float64 the TOML encoder expects.
func tomlValues(value any) any {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, item := range v {
			out[key] = tomlValues(item)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = tomlValues(item)
		}
		return out
	case json.Number:
		if i, err := v.Int64(); err == nil {
			return i
		}
		f, _ := v.Float64()
		return f
	}
	return value
}

func getPath(table map[string]any, path []string) (any, bool) {
	for i, key := range path {
		value, ok := table[key]
		if !ok {
			return nil, false
		}
		if i == len(path)-1 {
			return value, true
		}
		if table, ok = value.(map[string]any); !ok {
			return nil, false
		}
	}
	return nil, false
}

func setPath(table map[string]any, path []string, value any) {
	for _, key := range path[:len(path)-1] {
		next, ok := table[key].(map[string]any)
		if !ok {
			next = map[string]any{}
			table[key] = next
		}
		table = next
	}
	table[path[len(path)-1]] = value
}

// deletePath removes a value and any table it leaves empty.
func deletePath(table map[string]any, path []string) {
	if len(path) == 1 {
		delete(table, path[0])
		return
	}
	next, ok := table[path[0]].(map[string]any)
	if !ok {
		return
	}
	deletePath(next, path[1:])
	if len(next) == 0 {
		delete(table, path[0])
	}
}

// processingOf reads the profile fields a feed table sets.
func processingOf(table map[string]any) ProfileSettings {
	out := ProfileSettings{}
	for _, field := range profileFields {
		if value, ok := getPath(table, strings.Split(field, ".")); ok {
			out[field] = value
		}
	}
	return out
}

// ProfileChange is one field whose value copying the profile would change. A nil value is unset.
type ProfileChange struct {
	Field   string `json:"field"`
	Current any    `json:"current"`
	Profile any    `json:"profile"`
}

// profileChanges lists, in field order, every field where the feed and the profile differ.
func profileChanges(current, profile ProfileSettings) []ProfileChange {
	changes := []ProfileChange{}
	for _, field := range profileFields {
		if !reflect.DeepEqual(plainJSON(current[field]), plainJSON(profile[field])) {
			changes = append(changes, ProfileChange{Field: field, Current: current[field], Profile: profile[field]})
		}
	}
	return changes
}

// plainJSON gives a value the form JSON decoding without UseNumber gives, so 5, 5.0 and
// json.Number("5") compare equal.
func plainJSON(value any) any {
	data, err := json.Marshal(value)
	if err != nil {
		return value
	}
	var out any
	if json.Unmarshal(data, &out) != nil {
		return value
	}
	return out
}

// copyProfile makes a feed table's processing settings exactly the profile's.
func copyProfile(table map[string]any, profile ProfileSettings) {
	for _, field := range profileFields {
		path := strings.Split(field, ".")
		if value, ok := profile[field]; ok {
			setPath(table, path, value)
		} else {
			deletePath(table, path)
		}
	}
}

// profileToken fingerprints both sides of a copy preview: the feed's current processing values
// and the profile revision. Either changing makes an earlier preview stale.
func profileToken(feedID string, current ProfileSettings, profileID, revision int64) (string, error) {
	data, err := json.Marshal(struct {
		Feed     string
		Current  any
		Profile  int64
		Revision int64
	}{feedID, plainJSON(current), profileID, revision})
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:]), nil
}
