package main

// Importing feeds from the configuration file into the management store, and exporting them back.
// Decisions: docs/wayfinder/tickets/0008-configuration-ownership.md. The first start imports the
// file (managed_config.go); podsync --reimport previews and applies later file changes.

import (
	"context"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/pelletier/go-toml"
	"github.com/pkg/errors"

	"github.com/mxpv/podsync/pkg/configschema"
	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/safeguard"
)

var (
	configSchemaOnce sync.Once
	configSchemaVal  *configschema.Schema
)

// configSchema is the schema used to lay out rendered TOML.
func configSchema() *configschema.Schema {
	configSchemaOnce.Do(func() {
		configSchemaVal = configschema.Generate(reflect.TypeOf(Config{}))
	})
	return configSchemaVal
}

// feedImport is one feed as read from the configuration file.
type feedImport struct {
	ID        string
	Raw       map[string]interface{} // the feed table as written, aliases included
	Present   []string               // dotted key paths present in Raw, sorted
	Canonical map[string]interface{} // canonical keys only, with the same effective settings
}

// importFeeds reads the feeds of a configuration file. The whole file must load and validate
// first, so nothing is imported from a configuration Podsync would refuse.
func importFeeds(path string, data []byte) ([]feedImport, error) {
	if _, err := loadConfigData(path, data); err != nil {
		return nil, errors.Wrap(err, "the configuration does not load, so nothing was imported")
	}
	document, err := parseConfigDocument(configFormatFor(path), data)
	if err != nil {
		return nil, err
	}
	tables, _ := document["feeds"].(map[string]interface{})
	ids := make([]string, 0, len(tables))
	for id := range tables {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	imports := make([]feedImport, 0, len(ids))
	for _, id := range ids {
		raw, ok := tables[id].(map[string]interface{})
		if !ok {
			return nil, errors.Errorf("feeds.%s is not a table", id)
		}
		canonical, err := canonicalFeedTable(raw)
		if err != nil {
			return nil, errors.Wrapf(err, "feeds.%s", id)
		}
		imports = append(imports, feedImport{ID: id, Raw: raw, Present: presentPaths(raw, ""), Canonical: canonical})
	}
	return imports, nil
}

// canonicalFeedTable rewrites a feed table with canonical keys only, keeping its effective
// settings. It follows the runtime rules exactly:
//
//   - feed_custom is merged into custom the way mergeFeedCustom does: a non-empty string, true, a
//     present list, or an active sponsorblock table overrides custom. Empty and false values do not
//     override, but are kept when custom does not set the key, so they stay present.
//   - The flat sponsorBlockEnabled and sponsorBlockCategories keys become the nested sponsorblock
//     table when that table is inactive, the way feed.Custom.SponsorBlockConfig resolves them. That
//     resolution ignores min_votes, so it is dropped too. When the nested table is active, the flat
//     keys are ignored at runtime and are dropped.
//
// The original keys stay in the import record.
func canonicalFeedTable(raw map[string]interface{}) (map[string]interface{}, error) {
	out := deepCopyTable(raw)
	delete(out, "feed_custom")

	custom, hadCustom := out["custom"].(map[string]interface{})
	if !hadCustom {
		custom = map[string]interface{}{}
	}

	if alias, ok := raw["feed_custom"].(map[string]interface{}); ok {
		zero, err := aliasIsZero(alias)
		if err != nil {
			return nil, err
		}
		if !zero {
			mergeAliasTable(custom, alias)
		}
	}
	resolveFlatSponsorBlock(custom)

	if len(custom) > 0 || hadCustom {
		out["custom"] = custom
	}
	return out, nil
}

// aliasIsZero decodes a feed_custom table and applies the runtime's own zero test, so the merge
// is skipped exactly when mergeFeedCustom skips it.
func aliasIsZero(alias map[string]interface{}) (bool, error) {
	tree, err := toml.TreeFromMap(alias)
	if err != nil {
		return false, errors.Wrap(err, "read feed_custom")
	}
	var decoded feed.Custom
	if err := tree.Unmarshal(&decoded); err != nil {
		return false, errors.Wrap(err, "read feed_custom")
	}
	return isCustomZero(decoded), nil
}

func mergeAliasTable(custom, alias map[string]interface{}) {
	for key, value := range alias {
		switch key {
		case "sponsorblock":
			table, _ := value.(map[string]interface{})
			if sponsorBlockActive(table) {
				custom[key] = deepCopyValue(table)
			} else if _, has := custom[key]; !has && tableIsZero(table) {
				custom[key] = deepCopyValue(table)
			}
		case "subcategories", "sponsorBlockCategories":
			// The runtime overrides whenever the list is present, even when empty.
			custom[key] = deepCopyValue(value)
		default:
			if !scalarIsZero(value) {
				custom[key] = deepCopyValue(value)
			} else if _, has := custom[key]; !has {
				custom[key] = deepCopyValue(value)
			}
		}
	}
}

func resolveFlatSponsorBlock(custom map[string]interface{}) {
	enabled, hasEnabled := custom["sponsorBlockEnabled"]
	categories, hasCategories := custom["sponsorBlockCategories"]
	if !hasEnabled && !hasCategories {
		return
	}
	nested, _ := custom["sponsorblock"].(map[string]interface{})
	if !sponsorBlockActive(nested) {
		resolved := map[string]interface{}{}
		if hasEnabled {
			resolved["enabled"] = enabled
		}
		if hasCategories {
			resolved["categories"] = deepCopyValue(categories)
		}
		custom["sponsorblock"] = resolved
	}
	delete(custom, "sponsorBlockEnabled")
	delete(custom, "sponsorBlockCategories")
}

// sponsorBlockActive mirrors the runtime test: enabled, or categories present.
func sponsorBlockActive(table map[string]interface{}) bool {
	if table == nil {
		return false
	}
	if enabled, _ := table["enabled"].(bool); enabled {
		return true
	}
	_, hasCategories := table["categories"]
	return hasCategories
}

func tableIsZero(table map[string]interface{}) bool {
	for _, value := range table {
		if !scalarIsZero(value) {
			return false
		}
	}
	return true
}

func scalarIsZero(value interface{}) bool {
	switch v := value.(type) {
	case nil:
		return true
	case string:
		return v == ""
	case bool:
		return !v
	case int64:
		return v == 0
	case float64:
		return v == 0
	default:
		return false
	}
}

// presentPaths lists the dotted key paths set in a table. Arrays, including arrays of tables, are
// single entries.
func presentPaths(table map[string]interface{}, prefix string) []string {
	var paths []string
	for key, value := range table {
		path := key
		if prefix != "" {
			path = prefix + "." + key
		}
		if nested, ok := value.(map[string]interface{}); ok {
			paths = append(paths, presentPaths(nested, path)...)
			continue
		}
		paths = append(paths, path)
	}
	sort.Strings(paths)
	return paths
}

func deepCopyTable(table map[string]interface{}) map[string]interface{} {
	out := make(map[string]interface{}, len(table))
	for key, value := range table {
		out[key] = deepCopyValue(value)
	}
	return out
}

func deepCopyValue(value interface{}) interface{} {
	switch v := value.(type) {
	case map[string]interface{}:
		return deepCopyTable(v)
	case []interface{}:
		out := make([]interface{}, len(v))
		for i, item := range v {
			out[i] = deepCopyValue(item)
		}
		return out
	default:
		return v
	}
}

// renderFeedDocument renders one feed table as a TOML document, { feeds = { <id> = table } }.
func renderFeedDocument(id string, table map[string]interface{}) (string, error) {
	data, err := renderConfig(configFormatTOML, map[string]interface{}{"feeds": map[string]interface{}{id: table}}, configSchema())
	if err != nil {
		return "", errors.Wrapf(err, "render feeds.%s", id)
	}
	return string(data), nil
}

// parseFeedDocument reads a document written by renderFeedDocument back into the feed table.
func parseFeedDocument(id, text string) (map[string]interface{}, error) {
	document, err := parseConfigDocument(configFormatTOML, []byte(text))
	if err != nil {
		return nil, errors.Wrapf(err, "read stored feeds.%s", id)
	}
	feeds, _ := document["feeds"].(map[string]interface{})
	table, ok := feeds[id].(map[string]interface{})
	if !ok {
		return nil, errors.Errorf("stored document has no feeds.%s table", id)
	}
	return table, nil
}

// toStoreImports renders imports for the store.
func toStoreImports(imports []feedImport) ([]mgmtstore.ImportedFeed, error) {
	out := make([]mgmtstore.ImportedFeed, 0, len(imports))
	for _, f := range imports {
		settings, err := renderFeedDocument(f.ID, f.Canonical)
		if err != nil {
			return nil, err
		}
		raw, err := renderFeedDocument(f.ID, f.Raw)
		if err != nil {
			return nil, err
		}
		out = append(out, mgmtstore.ImportedFeed{ID: f.ID, Settings: settings, Raw: raw, Present: f.Present})
	}
	return out, nil
}

// pathsOfTier lists the configuration paths assigned to tier in settingTiers, sorted.
func pathsOfTier(tier settingTier) [][]string {
	var names []string
	for name, t := range settingTiers {
		if t == tier {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	paths := make([][]string, 0, len(names))
	for _, name := range names {
		paths = append(paths, strings.Split(name, "."))
	}
	return paths
}

var (
	// settingsPaths are the global management settings: every management path except feeds.
	settingsPaths = func() [][]string {
		var paths [][]string
		for _, path := range pathsOfTier(tierManagement) {
			if path[0] != "feeds" {
				paths = append(paths, path)
			}
		}
		return paths
	}()
)

func getPath(document map[string]interface{}, path []string) (interface{}, bool) {
	var current interface{} = document
	for _, key := range path {
		table, ok := current.(map[string]interface{})
		if !ok {
			return nil, false
		}
		if current, ok = table[key]; !ok {
			return nil, false
		}
	}
	return current, true
}

func setPath(document map[string]interface{}, path []string, value interface{}) {
	table := document
	for _, key := range path[:len(path)-1] {
		next, ok := table[key].(map[string]interface{})
		if !ok {
			next = map[string]interface{}{}
			table[key] = next
		}
		table = next
	}
	table[path[len(path)-1]] = value
}

// settingsTable copies the global management settings set in a document.
func settingsTable(document map[string]interface{}) map[string]interface{} {
	out := map[string]interface{}{}
	for _, path := range settingsPaths {
		if value, ok := getPath(document, path); ok {
			setPath(out, path, deepCopyValue(value))
		}
	}
	return out
}

// renderSettingsDocument renders the global management settings as a TOML document.
func renderSettingsDocument(table map[string]interface{}) (string, error) {
	data, err := renderConfig(configFormatTOML, table, configSchema())
	if err != nil {
		return "", errors.Wrap(err, "render the global management settings")
	}
	return string(data), nil
}

// fileSettingsDocument renders the global management settings a configuration file sets.
func fileSettingsDocument(path string, data []byte) (string, error) {
	document, err := parseConfigDocument(configFormatFor(path), data)
	if err != nil {
		return "", err
	}
	return renderSettingsDocument(settingsTable(document))
}

// importConfigFile is the first import of a configuration file into the store: its feeds and its
// global management settings. It returns the number of feeds imported.
func importConfigFile(ctx context.Context, store *mgmtstore.Store, path string, data []byte) (int, error) {
	imports, err := importFeeds(path, data)
	if err != nil {
		return 0, err
	}
	records, err := toStoreImports(imports)
	if err != nil {
		return 0, err
	}
	settings, err := fileSettingsDocument(path, data)
	if err != nil {
		return 0, err
	}
	return len(records), store.Import(ctx, path, records, settings)
}

// reimportPlan is a preview of what a re-import would change. Nothing is written until
// applyReimport is called with it. A re-import adds and updates; it removes feeds only with the
// typed confirmation of the shared safeguard (see confirmRemoval).
type reimportPlan struct {
	Added     []string
	Changed   map[string][]string // feed ID to the canonical key paths whose values differ
	Unchanged []string
	// NotInFile lists stored feeds the file does not have. They are kept unless their removal is
	// confirmed with Removal's token and their count typed.
	NotInFile []string
	Removal   safeguard.Seal
	revisions map[string]int64 // stored revision of every feed in NotInFile
	// SettingsChanged lists the global management settings whose values differ.
	SettingsChanged []string
	changes         mgmtstore.ReimportChanges
}

// empty reports whether applying the plan would change nothing.
func (p *reimportPlan) empty() bool {
	return len(p.Added) == 0 && len(p.Changed) == 0 && len(p.SettingsChanged) == 0
}

// previewReimport compares a configuration file with the store and reports the differences.
func previewReimport(ctx context.Context, store *mgmtstore.Store, path string, data []byte) (*reimportPlan, error) {
	imports, err := importFeeds(path, data)
	if err != nil {
		return nil, err
	}
	incoming, err := toStoreImports(imports)
	if err != nil {
		return nil, err
	}
	stored, err := store.Feeds(ctx)
	if err != nil {
		return nil, err
	}
	settings, _, err := store.Settings(ctx)
	if err != nil {
		return nil, err
	}
	fileSettings, err := fileSettingsDocument(path, data)
	if err != nil {
		return nil, err
	}

	plan := &reimportPlan{Changed: map[string][]string{}, changes: mgmtstore.ReimportChanges{Expected: map[string]int64{}}}
	current := make(map[string]mgmtstore.FeedRecord, len(stored))
	for _, f := range stored {
		current[f.ID] = f
	}
	seen := map[string]bool{}
	for _, f := range incoming {
		seen[f.ID] = true
		existing, ok := current[f.ID]
		if !ok {
			plan.Added = append(plan.Added, f.ID)
			plan.changes.Upsert = append(plan.changes.Upsert, f)
			continue
		}
		if existing.Settings == f.Settings {
			plan.Unchanged = append(plan.Unchanged, f.ID)
			continue
		}
		keys, err := changedKeys(f.ID, existing.Settings, f.Settings)
		if err != nil {
			return nil, err
		}
		plan.Changed[f.ID] = keys
		plan.changes.Upsert = append(plan.changes.Upsert, f)
		plan.changes.Expected[f.ID] = existing.Revision
	}
	plan.revisions = map[string]int64{}
	for _, f := range stored {
		if !seen[f.ID] {
			plan.NotInFile = append(plan.NotInFile, f.ID)
			plan.revisions[f.ID] = f.Revision
		}
	}
	if len(plan.NotInFile) > 0 {
		// The token covers each feed to remove at the revision shown, so a feed edited or
		// removed since the preview makes it stale. The typed text is how many there are.
		plan.Removal, err = safeguard.Typed(plan.revisions, strconv.Itoa(len(plan.NotInFile)))
		if err != nil {
			return nil, err
		}
	}
	if fileSettings != settings.Settings {
		before, err := parseConfigDocument(configFormatTOML, []byte(settings.Settings))
		if err != nil {
			return nil, err
		}
		after, err := parseConfigDocument(configFormatTOML, []byte(fileSettings))
		if err != nil {
			return nil, err
		}
		plan.SettingsChanged = changedLeaves(before, after)
		plan.changes.Settings = &fileSettings
		plan.changes.ExpectedSettings = settings.Revision
	}
	return plan, nil
}

// confirmRemoval adds the feeds missing from the file to the plan's writes, only when req carries
// the preview's removal token and the number of those feeds typed.
func (p *reimportPlan) confirmRemoval(req safeguard.Request) error {
	if len(p.NotInFile) == 0 {
		return errors.New("no feed is missing from the file, so there is nothing to remove")
	}
	if err := p.Removal.Check(req); err != nil {
		return err
	}
	p.changes.Remove = p.NotInFile
	for id, revision := range p.revisions {
		p.changes.Expected[id] = revision
	}
	return nil
}

// applyReimport writes a previewed re-import. It fails without writing anything if a feed changed
// after the preview.
func applyReimport(ctx context.Context, store *mgmtstore.Store, source string, plan *reimportPlan) error {
	return store.ApplyReimport(ctx, source, plan.changes)
}

func changedKeys(id, before, after string) ([]string, error) {
	old, err := parseFeedDocument(id, before)
	if err != nil {
		return nil, err
	}
	updated, err := parseFeedDocument(id, after)
	if err != nil {
		return nil, err
	}
	return changedLeaves(old, updated), nil
}

// changedLeaves lists the dotted key paths whose values differ between two tables.
func changedLeaves(old, updated map[string]interface{}) []string {
	oldLeaves, newLeaves := leafValues(old, ""), leafValues(updated, "")
	var keys []string
	for path, value := range newLeaves {
		if previous, ok := oldLeaves[path]; !ok || !reflect.DeepEqual(previous, value) {
			keys = append(keys, path)
		}
	}
	for path := range oldLeaves {
		if _, ok := newLeaves[path]; !ok {
			keys = append(keys, path)
		}
	}
	sort.Strings(keys)
	return keys
}

func leafValues(table map[string]interface{}, prefix string) map[string]interface{} {
	out := map[string]interface{}{}
	for key, value := range table {
		path := key
		if prefix != "" {
			path = prefix + "." + key
		}
		if nested, ok := value.(map[string]interface{}); ok {
			for p, v := range leafValues(nested, path) {
				out[p] = v
			}
			continue
		}
		out[path] = value
	}
	return out
}

// exportFeeds returns every stored feed as a feed table. With verbatimUnchanged, a feed that has
// not changed since it was imported is exported exactly as the file wrote it, aliases included.
// Every other feed is exported with canonical keys.
func exportFeeds(ctx context.Context, store *mgmtstore.Store, verbatimUnchanged bool) (map[string]interface{}, error) {
	feeds, err := store.Feeds(ctx)
	if err != nil {
		return nil, err
	}
	records, err := store.ImportRecords(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]interface{}, len(feeds))
	for _, f := range feeds {
		text := f.Settings
		if record, ok := records[f.ID]; ok && verbatimUnchanged && record.Revision == f.Revision {
			text = record.Raw
		}
		table, err := parseFeedDocument(f.ID, text)
		if err != nil {
			return nil, err
		}
		out[f.ID] = table
	}
	return out, nil
}

// renderFeedsExport renders exported feed tables as a TOML document.
func renderFeedsExport(feeds map[string]interface{}) ([]byte, error) {
	return renderConfig(configFormatTOML, map[string]interface{}{"feeds": feeds}, configSchema())
}
