---
id: P4-8
title: Show scheduled updates as operations
phase: 4
status: open
assignee: unassigned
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
