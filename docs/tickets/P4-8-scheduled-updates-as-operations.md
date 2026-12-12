---
id: P4-8
title: Show scheduled updates as operations
phase: 4
status: closed
assignee: josh
depends_on: P4-4, P4-6a
source: found while building P4-6a
---

## Goal

Make the interface's view of running work complete. Today only updates started from the interface ("Update now") are registered as operations, so the Library's "In production" block and its running-updates count miss every update the scheduler starts on its own.

## Acceptance criteria

- An update started by the scheduler is registered as an operation (kind `feed-update`, with its `feed_id`) when it starts and finishes as succeeded or failed, using the same watcher hook as "Update now" (`EnqueueWatched`).
- An operation started by "Update now" and a scheduled update of the same feed are one operation, not two.
- The owner of a scheduled operation is recorded as the system, not a user. Administrators see it; a listener never does.
- Finished operations stay within the registry's existing caps, so a busy installation does not grow it.
- The Library's "In production" block and running count include scheduled updates, checked in a browser.
- Failure messages keep the existing rule: no URL query strings or keys reach the page.

## Result

- **One path for every feed update** (`services/admin/feed_update.go`). `FollowFeedUpdate` holds the step "Update now" used: join the running `feed-update` operation of the feed, or start one and queue the update with `EnqueueWatched` and the watcher that moves it. "Update now" and the schedule both call it, so one key (`feed-update:<feed ID>`), taken under the registry's lock, decides which caller starts the operation. The other caller follows it.
- **The schedule** (`cmd/podsync/admin.go`, `main.go`). The schedule queues through `scheduledUpdates`, which calls `FollowFeedUpdate` with the system as owner. The binary builds one registry and passes it to the admin server (`admin.Options.Operations`). Initial updates at startup go through the same path.
- **System owner** (`pkg/operation`). `OwnerSystem` is `(system)`. The parentheses keep it out of local usernames, and `Visible` refuses it to every listener, whatever the listener's name. Every admin route already refuses listeners (`TestEveryAdminRouteIsAuthorized`).
- **Caps.** Unchanged. Each feed has at most one unfinished operation, because of the key. Finished operations are kept for an hour, at most 200.
- **Failure messages.** The same watcher as before: an update error becomes "The update failed. The Podsync log has the details.", and the error with its URL stays in the log.
- **Tests.** `TestScheduledFeedUpdateIsAnOperation`, `TestUpdateNowOwnsTheOperationAScheduledRunJoins`, `TestFollowFeedUpdateDiscardsWhatCouldNotBeQueued`, `TestSystemOperationsAreForAdministrators` (an administrator lists it; a listener gets `403` from the list and the get), `TestUpdateNowAndScheduleRace` (16 scheduled and 16 "Update now" requests at once against a real `update.Scheduler`: one operation, one update run; under `-race`), `TestScheduledUpdatesAreOperations`, and `TestVisible` gains the system owner. With `FollowFeedUpdate` changed to start an operation without the key, the race test sees 32 operations and fails.

**Browser run** against the built binary in headless Brave, over CDP (scratch scripts, outside the repository). A YouTube feed with `cron_schedule = "@every 20s"` and a proxy that holds every outbound connection. The schedule started the update. `/api/v1/operations` showed one `feed-update` for `news.daily`, owner `(system)`, running, beside the Rumble feed's initial update. The Library said "2 updates running" and listed both under In production. The studio's In production showed it. Pressing Update now left one operation with the same ID and owner. Releasing the proxy failed the update with the generic message, with no key or query string. The console showed no errors.

Not done:

- The Library and the studio do not poll, so a scheduled update that starts or ends while the page is open shows on the next load or when the tab is shown again (`docs/ui/workspaces.md`).
- A scheduled operation's label names the feed by ID ("Update news.daily"), as "Update now" operations already did. The Library shows the feed title beside it; the studio shows the label.
- A listener's view was not checked in a browser, because the admin server refuses listener sign-in. The tests cover it.
