package engine

import (
	"github.com/mxpv/podsync/pkg/mgmtstore"
)

// Keep is how many downloaded binaries the Engine Room keeps. The deployment's own binary is
// not one of them: it is always available.
const Keep = 3

// The plans below are pure: each takes the stored state and returns the change to write, so the
// rules (what is kept, what runs, what a pin holds) live in one place and are tested directly.

// planInstall adds a downloaded version. It runs at once unless a pin holds the active binary.
// Then the newest versions are kept, up to Keep, and the active version is always among them.
func planInstall(state mgmtstore.EngineState, version mgmtstore.EngineVersion) mgmtstore.EngineChange {
	change := mgmtstore.EngineChange{Install: &version, Active: state.Active, Pinned: state.Pinned}
	installed := mgmtstore.EngineEvent{Action: mgmtstore.EngineInstalled, Version: version.ID}
	if state.Pinned {
		installed.Detail = "Kept, not used: " + state.Active + " is pinned."
	} else {
		change.Active = version.ID
		installed.Previous = state.Active
	}
	change.Events = append(change.Events, installed)

	newestFirst := append([]mgmtstore.EngineVersion{version}, state.Versions...)
	kept := 0
	if change.Active != mgmtstore.EngineSystem {
		kept = 1 // the active version always stays
	}
	for _, v := range newestFirst {
		if v.ID == change.Active {
			continue
		}
		if kept < Keep {
			kept++
			continue
		}
		change.Remove = append(change.Remove, v.ID)
		change.Events = append(change.Events, mgmtstore.EngineEvent{Action: mgmtstore.EnginePruned, Version: v.ID})
	}
	return change
}

// planRollback makes a kept version, or the deployment binary, the one that runs. A pin on a
// different binary refuses it. It returns false when target already runs.
func planRollback(state mgmtstore.EngineState, target, actor string) (mgmtstore.EngineChange, bool, error) {
	if err := checkTarget(state, target); err != nil {
		return mgmtstore.EngineChange{}, false, err
	}
	if target == state.Active {
		return mgmtstore.EngineChange{}, false, nil
	}
	if state.Pinned {
		return mgmtstore.EngineChange{}, false, &PinnedError{Pinned: state.Active}
	}
	return mgmtstore.EngineChange{Active: target, Events: []mgmtstore.EngineEvent{
		{Action: mgmtstore.EngineRolledBack, Version: target, Previous: state.Active, Actor: actor},
	}}, true, nil
}

// planPin holds a binary: it runs, it is never pruned, and self-update does not replace it. A pin
// on a different binary refuses it; unpin that one first.
func planPin(state mgmtstore.EngineState, target, actor string) (mgmtstore.EngineChange, bool, error) {
	if err := checkTarget(state, target); err != nil {
		return mgmtstore.EngineChange{}, false, err
	}
	if state.Pinned {
		if target == state.Active {
			return mgmtstore.EngineChange{}, false, nil
		}
		return mgmtstore.EngineChange{}, false, &PinnedError{Pinned: state.Active}
	}
	event := mgmtstore.EngineEvent{Action: mgmtstore.EnginePinned, Version: target, Actor: actor}
	if target != state.Active {
		event.Previous = state.Active
	}
	return mgmtstore.EngineChange{Active: target, Pinned: true, Events: []mgmtstore.EngineEvent{event}}, true, nil
}

// planUnpin releases the pin. The binary keeps running until a self-update or a rollback.
func planUnpin(state mgmtstore.EngineState, actor string) (mgmtstore.EngineChange, bool) {
	if !state.Pinned {
		return mgmtstore.EngineChange{}, false
	}
	return mgmtstore.EngineChange{Active: state.Active, Events: []mgmtstore.EngineEvent{
		{Action: mgmtstore.EngineUnpinned, Version: state.Active, Actor: actor},
	}}, true
}

func checkTarget(state mgmtstore.EngineState, target string) error {
	if target == mgmtstore.EngineSystem || kept(state, target) {
		return nil
	}
	return ErrUnknownVersion
}

func kept(state mgmtstore.EngineState, id string) bool {
	for _, v := range state.Versions {
		if v.ID == id {
			return true
		}
	}
	return false
}
