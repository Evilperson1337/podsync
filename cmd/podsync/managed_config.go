package main

// The running configuration is composed from two owners (docs/wayfinder/tickets/0008-configuration-ownership.md):
// deployment and secret settings come from the configuration file, and management settings (feeds,
// the global cleanup default, downloader.self_update and downloader.timeout) from the management
// store. The file seeds the store once, on the first start; after that, file edits to management
// settings are ignored with a warning, and only a previewed re-import applies them.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"sort"
	"sync"

	"github.com/pkg/errors"
	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/pkg/mgmtstore"
)

// secretPaths are the secret references, which stay in the configuration file.
var secretPaths = pathsOfTier(tierSecret)

// deletePath removes a value, and any table the removal leaves empty.
func deletePath(document map[string]interface{}, path []string) {
	if len(path) == 1 {
		delete(document, path[0])
		return
	}
	next, ok := document[path[0]].(map[string]interface{})
	if !ok {
		return
	}
	deletePath(next, path[1:])
	if len(next) == 0 {
		delete(document, path[0])
	}
}

// composeDocument returns a configuration document with the management settings of fileDocument
// replaced by feeds and settings.
func composeDocument(fileDocument, feeds, settings map[string]interface{}) map[string]interface{} {
	out := deepCopyTable(fileDocument)
	delete(out, "feeds")
	for _, path := range settingsPaths {
		deletePath(out, path)
	}
	if len(feeds) > 0 {
		out["feeds"] = deepCopyTable(feeds)
	}
	for _, path := range settingsPaths {
		if value, ok := getPath(settings, path); ok {
			setPath(out, path, deepCopyValue(value))
		}
	}
	return out
}

// managementState is what the store holds, parsed.
type managementState struct {
	feeds        map[string]interface{} // feed ID to canonical feed table
	feedText     map[string]string      // feed ID to its stored TOML document
	settings     map[string]interface{}
	settingsText string
	// fingerprint changes whenever any stored setting does.
	fingerprint string
}

// managedConfig composes the running configuration from the configuration file and the store.
type managedConfig struct {
	path  string
	store *mgmtstore.Store

	mu sync.Mutex
	// warned holds what a drift warning was logged for since this start: feed IDs, and
	// settingsDriftKey for the global settings.
	warned map[string]bool
}

const settingsDriftKey = "\x00settings"

func newManagedConfig(path string, store *mgmtstore.Store) *managedConfig {
	return &managedConfig{path: path, store: store, warned: map[string]bool{}}
}

func (m *managedConfig) format() configFormat {
	return configFormatFor(m.path)
}

// load reads the management settings from the store.
func (m *managedConfig) load(ctx context.Context) (managementState, error) {
	records, err := m.store.Feeds(ctx)
	if err != nil {
		return managementState{}, err
	}
	settings, _, err := m.store.Settings(ctx)
	if err != nil {
		return managementState{}, err
	}
	state := managementState{
		feeds:        make(map[string]interface{}, len(records)),
		feedText:     make(map[string]string, len(records)),
		settingsText: settings.Settings,
	}
	hash := sha256.New()
	for _, record := range records {
		table, err := parseFeedDocument(record.ID, record.Settings)
		if err != nil {
			return managementState{}, err
		}
		state.feeds[record.ID] = table
		state.feedText[record.ID] = record.Settings
		hash.Write([]byte(record.ID + "\x00" + record.Settings + "\x00"))
	}
	if state.settings, err = parseConfigDocument(configFormatTOML, []byte(settings.Settings)); err != nil {
		return managementState{}, errors.Wrap(err, "read the stored global management settings")
	}
	hash.Write([]byte("\x01" + settings.Settings))
	state.fingerprint = hex.EncodeToString(hash.Sum(nil))
	return state, nil
}

// seed imports the configuration file into the store on the first start. It reports whether it did.
func (m *managedConfig) seed(ctx context.Context, fileData []byte) (bool, error) {
	imported, err := m.store.Imported(ctx)
	if err != nil || imported {
		return false, err
	}
	count, err := importConfigFile(ctx, m.store, m.path, fileData)
	if err != nil {
		return false, errors.Wrap(err, "failed to import the configuration file into the management store")
	}
	log.WithField("config", absPath(m.path)).Infof("Imported %d feeds and the global cleanup and downloader settings into the management store. "+
		"From now on they are managed in the admin interface, and edits to them in the configuration file are ignored unless re-imported with podsync --reimport.", count)
	return true, nil
}

// compose returns the running configuration content: the file's deployment and secret settings
// with the store's management settings, in the file's format.
func (m *managedConfig) compose(ctx context.Context, fileData []byte) ([]byte, error) {
	document, err := parseConfigDocument(m.format(), fileData)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to parse %s", m.path)
	}
	state, err := m.load(ctx)
	if err != nil {
		return nil, err
	}
	return renderConfig(m.format(), composeDocument(document, state.feeds, state.settings), configSchema())
}

// readConfigFile reads the configuration file.
func readConfigFile(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to read %s", path)
	}
	return data, nil
}

// start seeds the store if needed and returns the running configuration.
func (m *managedConfig) start(ctx context.Context) (*Config, error) {
	data, err := readConfigFile(m.path)
	if err != nil {
		return nil, err
	}
	if _, err := m.seed(ctx, data); err != nil {
		return nil, err
	}
	m.warnFileDrift(ctx, data)
	composed, err := m.compose(ctx, data)
	if err != nil {
		return nil, err
	}
	return loadConfigData(m.path, composed)
}

// warnFileDrift logs, once per start for each feed and once for the global settings, a file edit
// to management settings made since the last import. The edit is not applied.
func (m *managedConfig) warnFileDrift(ctx context.Context, fileData []byte) {
	document, err := parseConfigDocument(m.format(), fileData)
	if err != nil {
		return // the reload reports the parse error
	}
	records, err := m.store.ImportRecords(ctx)
	if err != nil {
		log.WithError(err).Warn("could not compare the configuration file with the management store")
		return
	}
	stored, err := m.store.Feeds(ctx)
	if err != nil {
		log.WithError(err).Warn("could not compare the configuration file with the management store")
		return
	}
	inStore := make(map[string]bool, len(stored))
	for _, f := range stored {
		inStore[f.ID] = true
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	logger := log.WithField("config", absPath(m.path))
	once := func(key, message string) {
		if !m.warned[key] {
			m.warned[key] = true
			logger.Warn(message)
		}
	}
	warn := func(key, message string) {
		once(key, message+" Feeds and the global cleanup and downloader settings are managed in the management store; "+
			"preview applying the file with podsync --reimport, then apply it with podsync --reimport --apply.")
	}

	fileFeeds, _ := document["feeds"].(map[string]interface{})
	ids := make([]string, 0, len(fileFeeds))
	for id := range fileFeeds {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		raw, ok := fileFeeds[id].(map[string]interface{})
		if !ok {
			continue
		}
		record, imported := records[id]
		if !imported {
			if !inStore[id] {
				warn(id, "feeds."+id+" was added to the configuration file after it was imported, so it is not served.")
			}
			continue
		}
		text, err := renderFeedDocument(id, raw)
		if err == nil && text != record.Raw {
			warn(id, "feeds."+id+" changed in the configuration file after it was imported; the change is ignored.")
		}
	}
	removed := make([]string, 0, len(records))
	for id := range records {
		if _, ok := fileFeeds[id]; !ok {
			removed = append(removed, id)
		}
	}
	sort.Strings(removed)
	for _, id := range removed {
		once(id, "feeds."+id+" was removed from the configuration file after it was imported; it is still served. Run podsync --reimport to remove it with a typed confirmation, or remove it in the admin interface.")
	}

	settings, ok, err := m.store.Settings(ctx)
	if err != nil || !ok {
		return
	}
	text, err := renderSettingsDocument(settingsTable(document))
	if err == nil && text != settings.Imported {
		warn(settingsDriftKey, "The global cleanup or downloader.self_update or downloader.timeout settings changed in the configuration file after it was imported; the change is ignored.")
	}
}
