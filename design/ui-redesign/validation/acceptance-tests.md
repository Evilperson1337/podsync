# Acceptance test specification (not executed by this packaging pass)

| ID | Scenario | Required assertion |
|---|---|---|
| CFG-01 | Import supplied config in isolated fixture | 15 original feeds; all effective values equal before/after; no secret exposure |
| CFG-02 | Legacy aliases and explicit false/zero/empty | Presence and precedence preserved, including nested SponsorBlock and env tokens |
| CFG-03 | Empty install / last retirement | Bootstrap and empty catalog valid; defaults preserved |
| CFG-04 | Concurrent config saves | Revision conflict preserves draft; rebase then separate save |
| SCH-01 | Change schedule with in-flight job | No duplicate or overlapping jobs; cron precedence maintained |
| AUTH-01 | Listener requests admin API and diagnostics | Server rejects; not merely hidden navigation |
| AUTH-02 | Authorized/unauthorized RSS, OPML, enclosure, S3 routes | Scope enforced; revoked credentials denied; safe redirects/range requests |
| AUTH-03 | Session expires mid-draft or job | Protected content and player hidden; same-account eligible draft restored; other account cannot access |
| FEED-01 | Create feed | Stable ID, config registered, empty inventory, optional discovery operation |
| EP-01 | Unpublish episode | RSS omits GUID, catalog unavailable, media retained |
| EP-02 | Restore cleaned episode | Metadata/history preserved, correct stable ID and targeted recovery |
| META-01 | Manual title/description override then sync | RSS and listener updated; GUID stable; source sync cannot overwrite override |
| AUDIO-01 | SponsorBlock expected skip vs API error | Distinct reason codes; no false alert; processing history preserved |
| TRACE-01 | Failed download/hook | Historical argument/dependency/config evidence, redacted secrets, correlation ID |
| PUB-01 | RSS revision and endpoint validation | XML parse, unique GUID, dates, enclosure sizes/types, actual authorized delivery; no client-sync claim |
| STORE-01 | Missing, shared, protected and staged objects | Findings separate from lifecycle; unsafe deletion blocked after stale dry run |
| STORE-02 | Migration copy/cutover/rollback | Source unchanged until validated; stable URLs; rollback tested |
| BACK-01 | Backup corruption/incompatibility/key failure | Restore blocked; production intact; archive and rehearsal evidence distinct |
| BACK-02 | Isolated restore and cutover | Hooks/notifications/downloads disabled; functional verification and rollback |
| HOOK-01 | Direct vs shell mode and secret env | Explicit policy enforced server-side, timeout, ordering, no unprivileged execution |
| NOTIF-01 | Conflicting and feed-specific rules | Save-time conflict rejection; critical fallback; dedup/cooldown/quiet/digest semantics |
| NOTIF-02 | Delivery fails and recovers | Independent retry queue; incident recovery; publishing unaffected |
| RET-01 | Pause/unpublish/resume/archive/retire/restore | Independent state, restore paused/unpublished, preserve OPML preference and identity |
| RET-02 | Permanent deletion | Active jobs/shared/protected/unknown objects block; revalidate and audit |
| OPS-01 | Accepted/failed/cancelled/retried jobs | Accurate authoritative state; no false completion; idempotency |
| NET-01 | Disconnected write with unknown outcome | Reconcile before retry; stale state clearly labeled |
| UI-01 | All destinations at 390/768/1024/1440 | No unintended overflow, no duplicated headers, usable keyboard navigation |
| UI-02 | Audio and deep links/back/forward | Playback continuity, stable IDs, no unauthorized playback |
| A11Y-01 | Keyboard, screen reader, contrast, reduced motion, zoom | WCAG 2.2 AA target, manual plus automated evidence |

Rubric: usability 20, visual 15, consistency 15, workflow 15, accessibility 10, responsive 10, backend compatibility 10, rendering 5. Threshold 90/100 for design; passing score does not waive any critical security/data-integrity release gate. Record actual commands, fixtures, screenshots and results, distinguish prior reported tests from newly reproduced tests.
