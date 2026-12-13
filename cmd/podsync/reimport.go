package main

import (
	"context"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/pkg/errors"

	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/safeguard"
)

// runReimport compares the configuration file with the management store and prints what a
// re-import would add, change or remove. With apply, it writes the additions and changes. It
// removes the feeds the file no longer has only when removal carries the preview's removal token
// and their count typed (the shared safeguard of P6-7). It returns the exit code.
func runReimport(ctx context.Context, path string, apply bool, removal safeguard.Request, out io.Writer) int {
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
	removing := removal.Token != "" || removal.Confirm != ""
	if removing {
		if err := plan.confirmRemoval(removal); err != nil {
			return fail(errors.Wrap(removalRefusal(err), "nothing was written"))
		}
	}
	if plan.empty() && !removing {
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
		fmt.Fprintf(out, "  Feeds missing from the file, kept unless you confirm their removal (%d): %s\n",
			len(plan.NotInFile), strings.Join(plan.NotInFile, ", "))
		fmt.Fprintln(out, "  Removing a feed deletes its settings, import record, metadata overrides and reviews, and episode ledger"+
			" entries from the management store. Its media files and episode records stay in storage.")
		fmt.Fprintf(out, "  To remove them too, apply with --removal-token %s --confirm-removal <the number of feeds to remove>.\n",
			plan.Removal.Token)
	}
}

// removalRefusal says what to do about a refused removal.
func removalRefusal(err error) error {
	switch {
	case errors.Is(err, safeguard.ErrNoPlan):
		return errors.New("--confirm-removal needs the --removal-token from the preview")
	case errors.Is(err, safeguard.ErrNotTyped):
		return errors.New("--confirm-removal must be the number of feeds the preview lists for removal")
	case errors.Is(err, safeguard.ErrStale):
		return errors.New("the feeds to remove changed since the preview; run --reimport again and use its new --removal-token")
	}
	return err
}
