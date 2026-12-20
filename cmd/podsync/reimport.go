package main

import (
	"context"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/pkg/errors"

	"github.com/mxpv/podsync/pkg/mgmtstore"
)

// runReimport compares the configuration file with the management store and prints what a
// re-import would add or change. With apply, it writes the additions and changes. Feeds the file
// no longer has are kept: a feed is removed only by permanent deletion in Sunset Desk. It returns
// the exit code.
func runReimport(ctx context.Context, path string, apply bool, out io.Writer) int {
	fail := func(err error) int {
		fmt.Fprintf(out, "Re-import failed: %v\n", err)
		return 1
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		return fail(err)
	}
	store, err := openManagementStore(ctx, cfg.Database.ManagementFile)
	if err != nil {
		return fail(err)
	}
	defer func() { _ = store.Close() }()

	imported, err := store.Imported(ctx)
	if err != nil {
		return fail(err)
	}
	if !imported {
		fmt.Fprintf(out, "%s has not been imported yet; Podsync imports it when it next starts.\n", absPath(path))
		return 0
	}
	data, err := readConfigFile(path)
	if err != nil {
		return fail(err)
	}
	plan, err := previewReimport(ctx, store, path, data)
	if err != nil {
		return fail(err)
	}
	printReimportPlan(out, absPath(path), plan)
	if plan.empty() {
		fmt.Fprintln(out, "Nothing to apply.")
		return 0
	}
	if !apply {
		fmt.Fprintln(out, "Nothing was written. Run again with --reimport --apply to apply these changes.")
		return 0
	}
	if err := applyReimport(ctx, store, path, plan); err != nil {
		if errors.Is(err, mgmtstore.ErrRevisionConflict) {
			return fail(errors.Wrap(err, "nothing was written; run the re-import again"))
		}
		return fail(err)
	}
	fmt.Fprintln(out, "Applied. A running Podsync picks the changes up when it next reloads: send it SIGHUP, or restart it.")
	return 0
}

func printReimportPlan(out io.Writer, path string, plan *reimportPlan) {
	fmt.Fprintf(out, "Re-import from %s:\n", path)
	if len(plan.Added) > 0 {
		fmt.Fprintf(out, "  Add feeds: %s\n", strings.Join(plan.Added, ", "))
	}
	changed := make([]string, 0, len(plan.Changed))
	for id := range plan.Changed {
		changed = append(changed, id)
	}
	sort.Strings(changed)
	for _, id := range changed {
		fmt.Fprintf(out, "  Change feeds.%s: %s\n", id, strings.Join(plan.Changed[id], ", "))
	}
	if len(plan.SettingsChanged) > 0 {
		fmt.Fprintf(out, "  Change global settings: %s\n", strings.Join(plan.SettingsChanged, ", "))
	}
	fmt.Fprintf(out, "  Unchanged feeds: %d\n", len(plan.Unchanged))
	if len(plan.NotInFile) > 0 {
		fmt.Fprintf(out, "  Feeds missing from the file, kept (%d): %s\n", len(plan.NotInFile), strings.Join(plan.NotInFile, ", "))
		fmt.Fprintln(out, "  A re-import never removes a feed. To delete one permanently, retire it in Sunset Desk, then delete it there.")
	}
}
