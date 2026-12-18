package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/mxpv/podsync/pkg/archive"
	"github.com/mxpv/podsync/pkg/db"
	"github.com/mxpv/podsync/pkg/fs"
)

type storageMigrationPlan struct {
	path        string
	source      *Config
	destination *Config
	root        string
	id          string
	before      []byte
	after       []byte
}

func prepareStorageMigration(path, target string) (*storageMigrationPlan, error) {
	before, err := readConfigFile(path)
	if err != nil {
		return nil, err
	}
	source, err := loadConfigData(path, before)
	if err != nil {
		return nil, err
	}
	destination, err := LoadConfig(target)
	if err != nil {
		return nil, err
	}
	if source.Storage.Type != "local" || destination.Storage.Type != "s3" || destination.Storage.S3.Serve != fs.S3ServePodsync {
		return nil, fmt.Errorf("migration requires local source storage and S3 destination storage with serve = podsync to retain subscriber URLs")
	}
	root, err := filepath.EvalSymlinks(source.Storage.Local.DataDir)
	if err != nil {
		return nil, err
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(root)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("source storage is not a directory")
	}
	for _, sensitive := range []string{path, target, source.Database.Dir, source.Database.ManagementFile} {
		absolute, err := filepath.Abs(sensitive)
		if err != nil {
			return nil, err
		}
		if resolved, err := filepath.EvalSymlinks(absolute); err == nil {
			absolute = resolved
		}
		rel, err := filepath.Rel(root, absolute)
		if err == nil && (rel == "." || (!strings.HasPrefix(rel, ".."+string(filepath.Separator)) && rel != "..")) {
			return nil, fmt.Errorf("configuration and databases must be outside the media directory before migration")
		}
	}
	tree, err := parseConfigTree(configFormatFor(path), before)
	if err != nil {
		return nil, err
	}
	for _, override := range configEnvOverrides(tree, os.Environ()) {
		if len(override.Path) > 0 && override.Path[0] == "storage" {
			return nil, fmt.Errorf("remove storage environment overrides before migrating: %s", override.Variable)
		}
	}
	document := tree.ToMap()
	targetBytes, err := readConfigFile(target)
	if err != nil {
		return nil, err
	}
	targetDoc, err := parseConfigDocument(configFormatFor(target), targetBytes)
	if err != nil {
		return nil, err
	}
	storage, ok := targetDoc["storage"]
	if !ok {
		return nil, fmt.Errorf("destination configuration must contain an explicit storage section")
	}
	document["storage"] = storage
	// Signature tools still use local files after the media backend changes. Pin the existing
	// effective signature root instead of silently losing the local-storage fallback.
	if source.Signatures.RootDir == "" {
		if signatureRoot := source.signaturesRoot(); signatureRoot != "" {
			absolute, err := filepath.Abs(signatureRoot)
			if err != nil {
				return nil, err
			}
			settings, _ := document["signatures"].(map[string]interface{})
			if settings == nil {
				settings = map[string]interface{}{}
			}
			settings["root_dir"] = absolute
			document["signatures"] = settings
		}
	}
	after, err := renderConfig(configFormatFor(path), document, configSchema())
	if err != nil {
		return nil, err
	}
	validated, err := loadConfigData(path, after)
	if err != nil {
		return nil, err
	}
	if validated.Storage.Type != "s3" || validated.Storage.S3 != destination.Storage.S3 {
		return nil, fmt.Errorf("destination storage is not represented by its configuration section")
	}
	identity, _ := json.Marshal(struct {
		Root string
		S3   fs.S3Config
	}{root, destination.Storage.S3})
	hash := sha256.Sum256(identity)
	return &storageMigrationPlan{path: path, source: source, destination: destination, root: root, id: hex.EncodeToString(hash[:]), before: before, after: after}, nil
}

// runStorageMigration holds the episode database's process lock for the entire offline flow.
// A running Podsync using that database prevents both the copy and the final switch.
func runStorageMigration(ctx context.Context, path, target string, apply bool, out io.Writer) int {
	fail := func(err error) int {
		fmt.Fprintf(out, "Storage migration stopped: %v\nSource files were retained. Resume with the same source and destination configuration.\n", err)
		return 1
	}
	plan, err := prepareStorageMigration(path, target)
	if err != nil {
		return fail(err)
	}
	database, err := db.NewBadger(&plan.source.Database)
	if err != nil {
		return fail(fmt.Errorf("stop Podsync before migrating: %w", err))
	}
	defer database.Close()
	source, err := fs.NewLocal(plan.root, false)
	if err != nil {
		return fail(err)
	}
	if !apply {
		objects, err := archive.Inventory(ctx, source, nil)
		if err != nil {
			return fail(err)
		}
		var size int64
		for _, object := range objects {
			size += object.Size
			fmt.Fprintf(out, "  %s  %d bytes  %s\n", object.Name, object.Size, object.SHA256)
		}
		fmt.Fprintf(out, "Migration %s: %d objects, %d bytes. Source remains local until every destination checksum verifies.\nNothing was copied or switched. Run the same command with --apply to copy, verify and switch. Source files will remain on disk.\n", plan.id, len(objects), size)
		return 0
	}
	store, err := openManagementStore(ctx, plan.source.Database.ManagementFile)
	if err != nil {
		return fail(err)
	}
	defer store.Close()
	destination, err := fs.NewS3(plan.destination.Storage.S3)
	if err != nil {
		return fail(err)
	}
	_, err = archive.Migrate(ctx, source, destination, store, plan.id, func(done, total int) { fmt.Fprintf(out, "Verified %d of %d objects\n", done, total) })
	if err != nil {
		return fail(err)
	}
	if err := ctx.Err(); err != nil {
		return fail(err)
	}
	if err := switchMigrationConfig(plan); err != nil {
		return fail(err)
	}
	fmt.Fprintf(out, "Migration %s verified. Storage configuration switched to S3; start Podsync with %s. All source files remain at %s. No source files were deleted.\n", plan.id, absPath(path), plan.root)
	return 0
}

// switchMigrationConfig refuses concurrent file edits and uses a synced temporary file and rename.
// Unlike ordinary config edits it never falls back to truncating a single-file bind mount.
func switchMigrationConfig(plan *storageMigrationPlan) error {
	current, err := os.ReadFile(plan.path)
	if err != nil {
		return err
	}
	if !bytes.Equal(current, plan.before) {
		return fmt.Errorf("configuration changed during migration; nothing was switched")
	}
	hash := sha256.Sum256(plan.before)
	backup := plan.path + ".bak.storage-" + hex.EncodeToString(hash[:8])
	if existing, err := os.ReadFile(backup); os.IsNotExist(err) {
		if err := writeNewConfigFile(backup, plan.before, 0600); err != nil {
			return err
		}
	} else if err != nil {
		return err
	} else if !bytes.Equal(existing, plan.before) {
		return fmt.Errorf("migration backup already exists with different content")
	}
	info, err := os.Stat(plan.path)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(plan.path), ".storage-switch-*")
	if err != nil {
		return err
	}
	name := file.Name()
	defer os.Remove(name)
	if _, err := file.Write(plan.after); err != nil {
		file.Close()
		return err
	}
	if err := file.Chmod(info.Mode().Perm()); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	current, err = os.ReadFile(plan.path)
	if err != nil {
		return err
	}
	if !bytes.Equal(current, plan.before) {
		return fmt.Errorf("configuration changed before final switch; nothing was switched")
	}
	return os.Rename(name, plan.path)
}
