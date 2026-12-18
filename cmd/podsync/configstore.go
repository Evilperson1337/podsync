package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/go-multierror"
	"github.com/pelletier/go-toml"
	"github.com/pkg/errors"
	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/pkg/configschema"
	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/services/admin"
)

// defaultConfigBackups is how many previous configuration versions the admin interface keeps.
const defaultConfigBackups = 10

// backupTimeFormat is the timestamp in backup names: <config file>.bak.<UTC time>.
const backupTimeFormat = "20060102T150405Z"

// configEditorStore lets the admin interface read, validate and save the configuration. It works on
// the composed document (managedConfig): management settings are saved to the management store,
// secret references to the configuration file, and deployment settings are read-only.
type configEditorStore struct {
	path            string
	source          *managedConfig
	schema          *configschema.Schema
	reloader        *configReloader
	validateRuntime func(*Config) error
	maxBackups      int
	now             func() time.Time
	environ         func() []string

	mu sync.Mutex // serializes saves
}

func newConfigEditorStore(source *managedConfig, schema *configschema.Schema, reloader *configReloader, validateRuntime func(*Config) error) *configEditorStore {
	return &configEditorStore{
		path:            source.path,
		source:          source,
		schema:          schema,
		reloader:        reloader,
		validateRuntime: validateRuntime,
		maxBackups:      defaultConfigBackups,
		now:             time.Now,
		environ:         os.Environ,
	}
}

func (s *configEditorStore) format() configFormat {
	return configFormatFor(s.path)
}

// editorState is the configuration as the editor sees it, read at one moment.
type editorState struct {
	fileData     []byte
	fileDocument map[string]interface{}
	management   managementState
	document     map[string]interface{} // the file document with the store's management settings
	version      string
}

func (s *configEditorStore) state() (editorState, error) {
	data, err := os.ReadFile(s.path)
	if err != nil {
		return editorState{}, errors.Wrap(err, "failed to read the configuration file")
	}
	fileDocument, err := parseConfigDocument(s.format(), data)
	if err != nil {
		return editorState{}, errors.Wrap(err, "the configuration file cannot be parsed; fix it by hand or restore a backup")
	}
	management, err := s.source.load(context.Background())
	if err != nil {
		return editorState{}, err
	}
	return editorState{
		fileData:     data,
		fileDocument: fileDocument,
		management:   management,
		document:     composeDocument(fileDocument, management.feeds, management.settings),
		version:      configContentHash(append(append([]byte{}, data...), "\x00"+management.fingerprint...)),
	}, nil
}

// settingTierList lists settingTiers for the editor, sorted by path.
func settingTierList() []admin.SettingTier {
	names := make([]string, 0, len(settingTiers))
	for name := range settingTiers {
		names = append(names, name)
	}
	sort.Strings(names)
	tiers := make([]admin.SettingTier, 0, len(names))
	for _, name := range names {
		tiers = append(tiers, admin.SettingTier{Path: strings.Split(name, "."), Tier: string(settingTiers[name])})
	}
	return tiers
}

// Load returns the configuration as an editable document.
func (s *configEditorStore) Load() (admin.ConfigSnapshot, error) {
	state, err := s.state()
	if err != nil {
		return admin.ConfigSnapshot{}, err
	}
	tree, err := toml.TreeFromMap(state.document)
	if err != nil {
		return admin.ConfigSnapshot{}, errors.Wrap(err, "failed to read the configuration")
	}
	snapshot := admin.ConfigSnapshot{
		Path:         absPath(s.path),
		Format:       string(s.format()),
		Version:      state.version,
		Document:     state.document,
		EnvOverrides: configEnvOverrides(tree, s.environ()),
		Tiers:        settingTierList(),
	}
	if s.reloader != nil {
		snapshot.PendingRestart = s.reloader.PendingRestart()
	}
	return snapshot, nil
}

// Validate checks a document as if it were saved.
func (s *configEditorStore) Validate(document map[string]interface{}) (admin.Validation, error) {
	state, err := s.state()
	if err != nil {
		return admin.Validation{}, err
	}
	_, validation := s.check(state, document)
	return validation, nil
}

// check refuses changes to deployment settings, then validates the document through the normal
// loader. It returns the normalized document.
func (s *configEditorStore) check(state editorState, document map[string]interface{}) (map[string]interface{}, admin.Validation) {
	normalized, err := normalizeConfigValue(document, "")
	if err != nil {
		return nil, admin.Validation{Errors: []admin.ValidationIssue{admin.Issue(err.Error())}}
	}
	values, _ := normalized.(map[string]interface{})
	if values == nil {
		values = map[string]interface{}{}
	}
	if issues := feedKeyIssues(values); len(issues) > 0 {
		return nil, admin.Validation{Errors: issues}
	}
	if issues := deploymentEdits(state.fileDocument, values); len(issues) > 0 {
		return nil, admin.Validation{Errors: issues}
	}
	if issues := feedRemovals(state.management, values); len(issues) > 0 {
		return nil, admin.Validation{Errors: issues}
	}
	if issues := hookCommandEdits(state.document, values); len(issues) > 0 {
		return nil, admin.Validation{Errors: issues}
	}
	rendered, err := renderConfig(s.format(), values, s.schema)
	if err != nil {
		return nil, admin.Validation{Errors: []admin.ValidationIssue{admin.Issue(admin.RedactSecretValues(err.Error(), s.schema, document, values))}}
	}
	preview := ""
	if masked, ok := admin.MaskSecrets(values, s.schema).(map[string]interface{}); ok {
		if data, err := renderConfig(s.format(), masked, s.schema); err == nil {
			preview = string(data)
		}
	}
	validation := s.checkContent(rendered, preview)
	for i := range validation.Errors {
		validation.Errors[i].Message = admin.RedactSecretValues(validation.Errors[i].Message, s.schema, document, values)
	}
	return values, validation
}

// feedKeyIssues validates feed IDs before rendering, so a path-unsafe key is reported at
// feeds.<id> even when it cannot be represented in the config format.
func feedKeyIssues(document map[string]interface{}) []admin.ValidationIssue {
	feeds, _ := document["feeds"].(map[string]interface{})
	ids := make([]string, 0, len(feeds))
	for id := range feeds {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var issues []admin.ValidationIssue
	for _, id := range ids {
		if err := feed.ValidateID(id); err != nil {
			issues = append(issues, admin.Issue(err.Error(), "feeds", id))
		}
	}
	return issues
}

// feedRemovals reports each stored feed that document leaves out, renamed ones included. The editor
// cannot remove a feed: permanent deletion needs it retired, a backup, and the typed feed ID.
func feedRemovals(stored managementState, document map[string]interface{}) []admin.ValidationIssue {
	feeds, _ := document["feeds"].(map[string]interface{})
	var issues []admin.ValidationIssue
	for id := range stored.feedText {
		if _, ok := feeds[id]; !ok {
			issues = append(issues, admin.Issue(fmt.Sprintf("feeds.%s: a saved feed cannot be removed or renamed here. "+
				"Retire it in Sunset Desk, then delete it there.", id), "feeds", id))
		}
	}
	sort.Slice(issues, func(i, j int) bool { return issues[i].Message < issues[j].Message })
	return issues
}

// deploymentView is a document without its management settings and secret references.
func deploymentView(document map[string]interface{}) map[string]interface{} {
	out := deepCopyTable(document)
	delete(out, "feeds")
	for _, path := range settingsPaths {
		deletePath(out, path)
	}
	for _, path := range secretPaths {
		deletePath(out, path)
	}
	return out
}

// deploymentEdits reports each deployment setting that document changes from the file.
func deploymentEdits(fileDocument, document map[string]interface{}) []admin.ValidationIssue {
	comparable := func(document map[string]interface{}) map[string]interface{} {
		normalized, err := normalizeConfigValue(deploymentView(document), "")
		if err != nil {
			return map[string]interface{}{}
		}
		table, _ := canonicalConfigValue(normalized).(map[string]interface{})
		return table
	}
	var issues []admin.ValidationIssue
	for _, key := range changedLeaves(comparable(fileDocument), comparable(document)) {
		if _, known := tierOf(key); !known {
			continue // an unknown key; the loader reports it
		}
		issues = append(issues, admin.Issue(key+" is a deployment setting, so it is read-only here; change it in the configuration file or with an environment variable",
			strings.Split(key, ".")...))
	}
	return issues
}

// Render serializes a document in the configuration file's format without writing anything.
func (s *configEditorStore) Render(document map[string]interface{}) ([]byte, error) {
	normalized, err := normalizeConfigValue(document, "")
	if err != nil {
		return nil, err
	}
	values, _ := normalized.(map[string]interface{})
	if values == nil {
		values = map[string]interface{}{}
	}
	return renderConfig(s.format(), values, s.schema)
}

// Parse reads configuration content for review in the editor, as an import. Deployment settings
// keep their current values, since the editor cannot change them. Feeds, global settings and secret
// references the content sets replace the current ones, and the ones it lacks are kept: an import
// adds and updates, and never removes a feed.
func (s *configEditorStore) Parse(content []byte) (map[string]interface{}, error) {
	tree, err := parseConfigTree(s.format(), content)
	if err != nil {
		return nil, errors.Wrapf(err, "the file is not valid %s", strings.ToUpper(string(s.format())))
	}
	state, err := s.state()
	if err != nil {
		return nil, err
	}
	return importIntoDocument(state.document, tree.ToMap()), nil
}

func importIntoDocument(current, imported map[string]interface{}) map[string]interface{} {
	out := deepCopyTable(current)
	if feeds, ok := imported["feeds"].(map[string]interface{}); ok {
		for id, table := range feeds {
			setPath(out, []string{"feeds", id}, deepCopyValue(table))
		}
	}
	for _, paths := range [][][]string{settingsPaths, secretPaths} {
		for _, path := range paths {
			if value, ok := getPath(imported, path); ok {
				setPath(out, path, deepCopyValue(value))
			}
		}
	}
	return out
}

// checkContent validates configuration content with the loader and runtime checks. preview is
// rendered from a masked document so write-only secrets never reach the client.
func (s *configEditorStore) checkContent(data []byte, preview string) admin.Validation {
	validation := admin.Validation{Preview: preview}
	cfg, err := loadConfigData(s.path, data)
	if err != nil {
		validation.Errors = splitConfigErrors(err)
		return validation
	}
	if s.validateRuntime != nil {
		if err := s.validateRuntime(cfg); err != nil {
			validation.Errors = []admin.ValidationIssue{admin.Issue(err.Error())}
			return validation
		}
	}
	validation.Valid = true
	if s.reloader != nil {
		s.reloader.mu.Lock()
		validation.RestartRequired = restartOnlyChanges(s.reloader.startupConfig(), cfg)
		s.reloader.mu.Unlock()
	}
	return validation
}

// splitConfigErrors turns a validation error into one issue per problem, keeping the option path
// of each where the validator attached one.
func splitConfigErrors(err error) []admin.ValidationIssue {
	var multi *multierror.Error
	if errors.As(err, &multi) && len(multi.Errors) > 0 {
		issues := make([]admin.ValidationIssue, 0, len(multi.Errors))
		for _, item := range multi.Errors {
			issues = append(issues, admin.Issue(item.Error(), configschema.ErrorPath(item)...))
		}
		return issues
	}
	return []admin.ValidationIssue{admin.Issue(err.Error(), configschema.ErrorPath(err)...)}
}

// Save saves a document if the configuration is still at version: management settings to the
// store, and secret references to the configuration file. A change to a deployment setting is
// refused.
func (s *configEditorStore) Save(document map[string]interface{}, version string, user string) (admin.SaveResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.state()
	if err != nil {
		return admin.SaveResult{}, err
	}
	if version == "" || version != state.version {
		return admin.SaveResult{}, admin.ErrConflict
	}
	values, validation := s.check(state, document)
	if !validation.Valid {
		return admin.SaveResult{Validation: validation}, admin.ErrInvalid
	}

	changes, err := managementChanges(state.management, values)
	if err != nil {
		return admin.SaveResult{}, err
	}
	nextFile, err := withSecretsOf(state.fileDocument, values)
	if err != nil {
		return admin.SaveResult{}, err
	}
	result := admin.SaveResult{Version: state.version, SavedAt: s.now().UTC(), Validation: validation}
	fileChanged := nextFile != nil
	if !fileChanged && changes.Empty() {
		return result, nil
	}

	logger := log.WithFields(log.Fields{"user": user, "config": s.path})
	if fileChanged {
		rendered, err := renderConfig(s.format(), nextFile, s.schema)
		if err != nil {
			return admin.SaveResult{}, err
		}
		if result.Backup, err = s.backup(state.fileData); err != nil {
			return admin.SaveResult{}, err
		}
		if err := writeFileReplacing(s.path, rendered); err != nil {
			return admin.SaveResult{}, err
		}
		logger = logger.WithField("backup", result.Backup)
	}
	if !changes.Empty() {
		if err := s.source.store.SaveManagement(context.Background(), changes); err != nil {
			return admin.SaveResult{}, err
		}
	}
	logger.Info("configuration saved via the admin interface")

	if s.reloader != nil {
		applied, reloadErr := s.reloader.Reload("admin: saved by " + user)
		result.FeedsAdded = applied.Added
		result.FeedsUpdated = applied.Updated
		result.FeedsRemoved = applied.Removed
		result.PendingRestart = s.reloader.PendingRestart()
		if reloadErr != nil {
			result.ReloadError = admin.RedactSecretValues(reloadErr.Error(), s.schema, document, values)
		}
	}
	if saved, err := s.state(); err == nil {
		result.Version = saved.version
	}
	return result, nil
}

// managementChanges compares the management settings of a document with the store.
func managementChanges(stored managementState, document map[string]interface{}) (mgmtstore.ManagementChanges, error) {
	var changes mgmtstore.ManagementChanges
	feeds, _ := document["feeds"].(map[string]interface{})
	ids := make([]string, 0, len(feeds))
	for id := range feeds {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		table, ok := feeds[id].(map[string]interface{})
		if !ok {
			return changes, errors.Errorf("feeds.%s is not a table", id)
		}
		canonical, err := canonicalFeedTable(table)
		if err != nil {
			return changes, errors.Wrapf(err, "feeds.%s", id)
		}
		text, err := renderFeedDocument(id, canonical)
		if err != nil {
			return changes, err
		}
		if text != stored.feedText[id] {
			changes.Upsert = append(changes.Upsert, mgmtstore.FeedSettings{ID: id, Settings: text})
		}
	}
	settings, err := renderSettingsDocument(settingsTable(document))
	if err != nil {
		return changes, err
	}
	if settings != stored.settingsText {
		changes.Settings = &settings
	}
	return changes, nil
}

// withSecretsOf returns the file document with the secret references of document, or nil when they
// are the same.
func withSecretsOf(fileDocument, document map[string]interface{}) (map[string]interface{}, error) {
	normalized, err := normalizeConfigValue(fileDocument, "")
	if err != nil {
		return nil, err
	}
	current, _ := normalized.(map[string]interface{})
	next := deepCopyTable(current)
	for _, path := range secretPaths {
		if value, ok := getPath(document, path); ok {
			setPath(next, path, deepCopyValue(value))
		} else {
			deletePath(next, path)
		}
	}
	if reflect.DeepEqual(canonicalConfigValue(current), canonicalConfigValue(next)) {
		return nil, nil
	}
	return next, nil
}

// Restore is refused: writing a previous file back would change deployment settings, which are
// read-only here, and the feeds in it are no longer read from the file.
func (s *configEditorStore) Restore(string, string, string) (admin.SaveResult, error) {
	return admin.SaveResult{Validation: admin.Validation{Errors: []admin.ValidationIssue{admin.Issue(
		"Restoring a previous configuration file is no longer available here. Feeds and the global cleanup and downloader settings " +
			"are kept in the management store, and the rest of the file holds deployment settings, which are read-only in the admin " +
			"interface. To roll the file back, copy a backup over it by hand.")}}}, admin.ErrInvalid
}

// backup copies the current content next to the configuration file and prunes old backups.
func (s *configEditorStore) backup(content []byte) (string, error) {
	dir, base := filepath.Dir(s.path), filepath.Base(s.path)
	stamp := s.now().UTC().Format(backupTimeFormat)
	name := base + ".bak." + stamp
	for i := 2; ; i++ {
		if _, err := os.Stat(filepath.Join(dir, name)); os.IsNotExist(err) {
			break
		}
		name = base + ".bak." + stamp + "-" + strconv.Itoa(i)
	}
	// Backups hold API tokens and the admin password hash, so keep them private.
	if err := os.WriteFile(filepath.Join(dir, name), content, 0600); err != nil {
		return "", errors.Wrap(err, "failed to back up the configuration file; nothing was changed")
	}

	backups, err := s.listBackups()
	if err == nil && len(backups) > s.maxBackups {
		for _, old := range backups[s.maxBackups:] {
			if err := os.Remove(filepath.Join(dir, old.Name)); err != nil {
				log.WithError(err).WithField("backup", old.Name).Warn("failed to remove an old configuration backup")
			}
		}
	}
	return name, nil
}

// Backups lists previous configuration versions, newest first.
func (s *configEditorStore) Backups() ([]admin.Backup, error) {
	return s.listBackups()
}

func (s *configEditorStore) listBackups() ([]admin.Backup, error) {
	dir, base := filepath.Dir(s.path), filepath.Base(s.path)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list configuration backups")
	}
	prefix := base + ".bak."
	var backups []admin.Backup
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasPrefix(name, prefix) {
			continue
		}
		stamp, _, _ := strings.Cut(strings.TrimPrefix(name, prefix), "-")
		created, err := time.Parse(backupTimeFormat, stamp)
		if err != nil {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		backups = append(backups, admin.Backup{Name: name, CreatedAt: created, Size: info.Size()})
	}
	sort.Slice(backups, func(i, j int) bool {
		if !backups[i].CreatedAt.Equal(backups[j].CreatedAt) {
			return backups[i].CreatedAt.After(backups[j].CreatedAt)
		}
		return backups[i].Name > backups[j].Name
	})
	return backups, nil
}

// writeFileReplacing replaces path with data atomically where possible, keeping its permissions.
// Renaming over a file fails when that file is itself a bind mount (a Docker single-file volume);
// the file is then rewritten in place.
func writeFileReplacing(path string, data []byte) error {
	mode := os.FileMode(0644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	dir, base := filepath.Dir(path), filepath.Base(path)
	tmp, err := os.CreateTemp(dir, "."+base+".tmp-*")
	if err == nil {
		tmpName := tmp.Name()
		_, err = tmp.Write(data)
		if err == nil {
			err = tmp.Sync()
		}
		if closeErr := tmp.Close(); err == nil {
			err = closeErr
		}
		if err == nil {
			err = os.Chmod(tmpName, mode)
		}
		if err == nil {
			if err = os.Rename(tmpName, path); err == nil {
				return nil
			}
		}
		_ = os.Remove(tmpName)
	}

	log.WithError(err).WithField("config", path).Warn("could not replace the configuration file atomically; rewriting it in place (mount the directory rather than the single file to avoid this)")
	file, openErr := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, mode)
	if openErr != nil {
		return errors.Wrap(openErr, "failed to write the configuration file")
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return errors.Wrap(err, "failed to write the configuration file")
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return errors.Wrap(err, "failed to write the configuration file")
	}
	return file.Close()
}

// configEnvOverrides lists options that environment variables override: PODSYNC__ keys and the
// PODSYNC_<PROVIDER>_API_KEY token variables.
func configEnvOverrides(tree *toml.Tree, environ []string) []admin.EnvOverride {
	overrides := []admin.EnvOverride{}
	target := reflect.TypeOf(Config{})
	for _, entry := range environ {
		name, value, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		if strings.HasPrefix(strings.ToUpper(name), configEnvPrefix) {
			keys, _, err := resolveConfigEnvPath(tree, target, strings.Split(name[len(configEnvPrefix):], "__"))
			if err == nil {
				overrides = append(overrides, admin.EnvOverride{Path: keys, Variable: name})
			}
			continue
		}
		for provider, variable := range legacyAPIKeyEnv {
			if name == variable && value != "" {
				overrides = append(overrides, admin.EnvOverride{Path: []string{"tokens", string(provider)}, Variable: name})
			}
		}
	}
	sort.Slice(overrides, func(i, j int) bool { return overrides[i].Variable < overrides[j].Variable })
	return overrides
}
