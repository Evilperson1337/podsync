// The shared state contract: the 16 states from the handoff's Shared States workspace
// (design/ui-redesign/workspaces/podsync-states-v4.html), each with its words, its fields and the
// behaviour the renderer (state-view.js) and the shell rely on. This module has no DOM.
//
// A state value is a plain object {kind, ...fields}. Build one with stateOf, which refuses an
// unknown kind, a missing required field, an unknown field and a field of the wrong type, or let
// fromOutcome derive one from an HTTP response. See docs/ui/states.md.

/**
 * @typedef {{kind: "loading", label?: string}} LoadingState
 * @typedef {{kind: "empty", heading?: string, message?: string, action?: string}} EmptyState
 * @typedef {{kind: "search", query: string}} SearchState
 * @typedef {{kind: "offline", lastConnected?: string}} OfflineState
 * @typedef {{kind: "degraded", capabilities: string[], evidenceHref?: string}} DegradedState
 * @typedef {{kind: "auth"}} AuthState
 * @typedef {{kind: "permission", message?: string}} PermissionState
 * @typedef {{kind: "maintenance", retryAfter?: number, message?: string}} MaintenanceState
 * @typedef {{kind: "dirty", message?: string}} DirtyState
 * @typedef {{kind: "conflict", serverRevision: string, baseRevision?: string}} ConflictState
 * @typedef {{kind: "progress", operationId: string | null, label?: string, status?: string, progress?: number, error?: string, retryable?: boolean}} ProgressState
 * @typedef {{kind: "destructive", action: string, impact: string}} DestructiveState
 * @typedef {{kind: "success", message: string}} SuccessState
 * @typedef {{kind: "failure", message: string, correlationId?: string, retryable?: boolean, intact?: string}} FailureState
 * @typedef {{kind: "combined"}} CombinedState
 * @typedef {{kind: "offlinejob", operationId: string | null, label?: string, progress?: number}} OfflineJobState
 * @typedef {LoadingState | EmptyState | SearchState | OfflineState | DegradedState | AuthState |
 *   PermissionState | MaintenanceState | DirtyState | ConflictState | ProgressState |
 *   DestructiveState | SuccessState | FailureState | CombinedState | OfflineJobState} State
 */

// Field types: each is a predicate with a name for error messages.
const type = (name, test) => Object.assign(test, { typeName: name });
const text = type("a string", (v) => typeof v === "string");
const words = type("a non-empty string", (v) => typeof v === "string" && v !== "");
const seconds = type("a non-negative number", (v) => typeof v === "number" && Number.isFinite(v) && v >= 0);
const percent = type("a number from 0 to 100", (v) => typeof v === "number" && v >= 0 && v <= 100);
const flag = type("a boolean", (v) => typeof v === "boolean");
const names = type("a non-empty array of strings", (v) => Array.isArray(v) && v.length > 0 && v.every((n) => typeof n === "string"));
const idOrNull = type("a string or null", (v) => v === null || typeof v === "string");

// Each entry: the handoff's words (title, headline, purpose, rule, accessibility, api), the fields
// a value may carry (required and optional, by type), and behaviour:
// - placement: "inline" draws into the host the caller gives (the stage by default); "banner",
//   "toast" and "operation" go to the shell's notice area; "dialog" asks with ps-confirm.
// - politeness: how the state is announced. "polite" goes to the shell's live region;
//   "assertive" is announced by the component's own role="alert"; "none" is announced by the
//   focus move into a dialog.
// - hidesProtected: the protected content around the state (stage, context bar) is cleared.
// - endsSession: the session is gone; the shell also clears the notices, keeps eligible drafts
//   hidden (drafts.js) and focuses the sign-in action.
// - retry: the state may offer a retry the user starts. Nothing retries automatically.
// - stale: data on screen is last known, and no write counts as saved.
const entries = {
  loading: {
    group: "Waiting & discovery",
    title: "Loading",
    headline: "Loading",
    purpose: "Preserve layout while the first request is pending.",
    rule: "Use a bounded skeleton; never fabricate loaded data.",
    accessibility: "Announce loading once; replace with results or a retryable error.",
    api: "Pending GET → 200 or explicit error; cancel obsolete requests.",
    required: {},
    optional: { label: words },
    placement: "inline",
    politeness: "polite",
  },
  empty: {
    group: "Waiting & discovery",
    title: "Empty",
    headline: "Nothing here yet",
    message: "There is nothing to show here yet.",
    purpose: "Distinguish a new library from a failed request.",
    rule: "Offer a relevant first action only to permitted users.",
    accessibility: "Use descriptive headings, not illustration-only messages.",
    api: "200 with empty collection; never substitute for a failed request.",
    required: {},
    optional: { heading: words, message: words, action: words },
    placement: "inline",
    politeness: "polite",
  },
  search: {
    group: "Waiting & discovery",
    title: "No search results",
    headline: "Nothing matches your search",
    purpose: "Keep the original library intact.",
    rule: "Preserve filters until the user explicitly clears them.",
    accessibility: "Announce result count without moving keyboard focus.",
    api: "200 with zero matches; keep query parameters.",
    required: { query: text },
    optional: {},
    placement: "inline",
    politeness: "polite",
  },
  offline: {
    group: "Connection & access",
    title: "Disconnected",
    headline: "Connection interrupted",
    message: "Showing the last loaded data. Changes cannot be saved until the connection is back.",
    purpose: "Keep previously loaded content visible when safe.",
    rule: "Label cached data as stale; do not accept writes as saved.",
    accessibility: "Provide retry; avoid repeated announcements.",
    api: "Transport failure; no write acknowledgement; reconcile unknown outcomes before retry.",
    required: {},
    optional: { lastConnected: words },
    placement: "banner",
    politeness: "polite",
    retry: true,
    stale: true,
  },
  degraded: {
    group: "Connection & access",
    title: "Degraded service",
    headline: "Some processing services are unavailable",
    purpose: "Keep healthy capabilities accessible.",
    rule: "Scope errors to affected capabilities; do not block the whole app.",
    accessibility: "Use text plus color; link to diagnostic evidence.",
    api: "Capability-specific health response; keep unaffected routes available.",
    required: { capabilities: names },
    optional: { evidenceHref: words },
    placement: "banner",
    politeness: "polite",
  },
  auth: {
    group: "Connection & access",
    title: "Session expired",
    headline: "Sign in to continue",
    message: "Your session is no longer valid. Protected content is hidden.",
    purpose: "Do not expose protected data after expiration.",
    rule: "Preserve non-sensitive drafts only when policy permits.",
    accessibility: "Focus the sign-in action; avoid automatic redirect loops.",
    api: "401 → clear protected view and reauthenticate.",
    required: {},
    optional: {},
    placement: "inline",
    politeness: "polite",
    hidesProtected: true,
    endsSession: true,
  },
  permission: {
    group: "Connection & access",
    title: "Permission denied",
    headline: "Your account cannot use this",
    message: "Signing in again will not change this. Ask an administrator if you need access.",
    purpose: "Distinguish authorization from authentication.",
    rule: "Never imply a retry will grant access.",
    accessibility: "Return to an allowed workspace.",
    api: "403 → show permitted navigation, no automatic retry.",
    required: {},
    optional: { message: words },
    placement: "inline",
    politeness: "polite",
    hidesProtected: true,
  },
  maintenance: {
    group: "Connection & access",
    title: "Maintenance",
    headline: "Podsync is in maintenance",
    message: "Existing data stays available. Changes and new jobs are paused.",
    purpose: "Explain which operations are disabled.",
    rule: "Show maintenance timing only when supplied by the server.",
    accessibility: "Do not promise recovery time.",
    api: "503 + optional Retry-After; scope disabled operations.",
    required: {},
    optional: { retryAfter: seconds, message: words },
    placement: "banner",
    politeness: "polite",
    retry: true,
  },
  dirty: {
    group: "Changes & recovery",
    title: "Unsaved changes",
    headline: "Leave without saving?",
    message: "Your changes have not been saved.",
    purpose: "Protect edits when leaving a workspace.",
    rule: "Offer save, discard or continue editing.",
    accessibility: "Do not trap users in a dialog.",
    api: "Local draft → conditional PATCH with revision; 2xx acknowledges save.",
    required: {},
    optional: { message: words },
    placement: "dialog",
    politeness: "none",
  },
  conflict: {
    group: "Changes & recovery",
    title: "Configuration conflict",
    headline: "A newer configuration exists",
    purpose: "Prevent lost updates when two administrators edit.",
    rule: "Compare revisions; do not overwrite silently.",
    accessibility: "Keep local draft and server values separately labeled.",
    api: "409 or 412 → retrieve latest revision; explicit field reconciliation.",
    required: { serverRevision: text },
    optional: { baseRevision: text, message: words, actionLabel: words },
    placement: "inline",
    politeness: "polite",
  },
  progress: {
    group: "Changes & recovery",
    title: "Background operation",
    headline: "Accepted, not finished",
    purpose: "Long-running jobs must survive navigation.",
    rule: "Use actual progress where available; cancel only when supported.",
    accessibility: "Announce milestones, not each percentage.",
    api: "202 + operation ID; poll or subscribe to authoritative state.",
    required: { operationId: idOrNull },
    optional: { label: words, status: words, progress: percent, error: words, retryable: flag },
    placement: "operation",
    politeness: "polite",
  },
  destructive: {
    group: "Changes & recovery",
    title: "Destructive action",
    headline: "This cannot be undone",
    purpose: "Separate reversible actions from permanent changes.",
    rule: "Require impact preview and fresh server eligibility checks.",
    accessibility: "Use an explicit action label and restore focus on cancellation.",
    api: "Fresh preflight + conditional authorized request; revalidate on server.",
    required: { action: words, impact: words },
    optional: {},
    placement: "dialog",
    politeness: "none",
  },
  success: {
    group: "Changes & recovery",
    title: "Success & toast",
    headline: "Done",
    purpose: "Acknowledge completed operations without interrupting work.",
    rule: "Show success only after server acknowledgment.",
    accessibility: "Use polite status announcements; offer dismissal.",
    api: "2xx acknowledgement; 202 means accepted, not completed.",
    required: { message: words },
    optional: {},
    placement: "toast",
    politeness: "polite",
  },
  failure: {
    group: "Changes & recovery",
    title: "Failure & recovery",
    headline: "Something failed",
    purpose: "Explain what failed and what remains intact.",
    rule: "Preserve existing publication; retry the smallest safe operation.",
    accessibility: "Show actionable reason and diagnostic reference.",
    api: "Typed failure + correlation ID; retry only safe operation.",
    required: { message: words },
    optional: { correlationId: text, retryable: flag, intact: words },
    placement: "inline",
    politeness: "assertive",
    retry: true,
  },
  combined: {
    group: "Combined conditions",
    title: "Session expired + draft",
    headline: "Sign in to continue",
    message: "Your session is no longer valid. Protected content is hidden. Your unsaved draft is held in this tab until you sign in again as the same account.",
    purpose: "Authentication takes precedence over local edits.",
    rule: "Hide protected content; retain only approved non-secret draft in memory until identity is revalidated.",
    accessibility: "No protected draft content is displayed until same-account reauthentication.",
    api: "401 takes precedence; discard draft if identity changes.",
    required: {},
    optional: {},
    placement: "inline",
    politeness: "polite",
    hidesProtected: true,
    endsSession: true,
  },
  offlinejob: {
    group: "Combined conditions",
    title: "Disconnected + job",
    headline: "Connection lost during a background operation",
    purpose: "Do not infer job completion from a lost connection.",
    rule: "Retain last acknowledged progress; disable cancellation while offline.",
    accessibility: "Announce stale progress and reconcile on reconnect.",
    api: "Transport failure → last acknowledged job status; reconcile by operation ID.",
    required: { operationId: idOrNull },
    optional: { label: words, progress: percent },
    placement: "operation",
    politeness: "polite",
    retry: true,
    stale: true,
  },
};

const DEFAULTS = { message: "", retry: false, stale: false, hidesProtected: false, endsSession: false };

/** The contract: one frozen entry per state kind. */
export const STATES = Object.freeze(
  Object.fromEntries(Object.entries(entries).map(([kind, entry]) => [kind, Object.freeze({ kind, ...DEFAULTS, ...entry })])),
);

/** The states grouped as the handoff lists them, in its order. */
export const GROUPS = Object.freeze(
  Object.values(STATES).reduce((groups, { group, kind }) => {
    (groups[group] ??= []).push(kind);
    return groups;
  }, {}),
);

/**
 * stateOf builds a state value, refusing anything the contract does not describe.
 * @param {State["kind"]} kind
 * @param {object} [fields]
 * @returns {State}
 */
export function stateOf(kind, fields = {}) {
  const spec = Object.hasOwn(STATES, kind) ? STATES[kind] : null;
  if (!spec) throw new TypeError(`stateOf: unknown state "${kind}"`);
  for (const name of Object.keys(spec.required)) {
    if (fields[name] === undefined) throw new TypeError(`stateOf ${kind}: missing ${name}`);
  }
  for (const [name, value] of Object.entries(fields)) {
    if (value === undefined) continue;
    const check = spec.required[name] ?? spec.optional[name];
    if (!check) throw new TypeError(`stateOf ${kind}: unknown field ${name}`);
    if (!check(value)) throw new TypeError(`stateOf ${kind}: ${name} must be ${check.typeName}`);
  }
  const defined = Object.entries(fields).filter(([, value]) => value !== undefined);
  return Object.freeze({ kind, ...Object.fromEntries(defined) });
}

/**
 * An HTTP outcome, as api.js returns it. status is 0 when no response arrived.
 * @typedef {{status: number, method?: string, body?: any, retryAfter?: number | null}} Outcome
 *
 * What the caller knows about the request.
 * @typedef {object} Context
 * @property {string} [query] the active search, if any
 * @property {boolean} [draftHeld] an eligible draft is held for this account
 * @property {{operationId: string | null, label?: string, progress?: number}} [job] the last acknowledged job
 * @property {string} [baseRevision] the revision the caller's draft is based on
 * @property {(body: any) => any[] | null} [items] picks the collection out of a 2xx body
 */

const SAFE_METHODS = new Set(["GET", "HEAD"]);

/**
 * fromOutcome is the one place an HTTP outcome becomes a state, following the handoff's api table.
 * It returns null when the outcome is ready to show as data. A 401 beats everything else.
 * @param {Outcome} outcome
 * @param {Context} [context]
 * @returns {State | null}
 */
export function fromOutcome({ status, method = "GET", body = null, retryAfter = null }, context = {}) {
  const { query = "", draftHeld = false, job = null, baseRevision, items = (b) => (Array.isArray(b) ? b : null) } = context;
  // The pkg/apierror body is {"error": {...}, "correlation_id"}. The configuration API
  // (services/admin/config_api.go) answers {"error": "text", "current": snapshot} instead.
  const error = typeof body?.error === "object" && body.error !== null ? body.error : { message: typeof body?.error === "string" ? body.error : undefined };
  if (status === 401) return stateOf(draftHeld ? "combined" : "auth");
  if (status === 0) {
    return job ? stateOf("offlinejob", { operationId: job.operationId, label: job.label, progress: job.progress }) : stateOf("offline");
  }
  if (status === 403) return stateOf("permission");
  if (status === 503 && error.maintenance === true) {
    return stateOf("maintenance", { retryAfter: retryAfter ?? undefined });
  }
  if (status === 409 || status === 412) {
    return stateOf("conflict", { serverRevision: String(error.current_revision ?? body?.current?.version ?? ""), baseRevision });
  }
  if (status === 202) {
    const id = typeof body?.operation_id === "string" && body.operation_id !== "" ? body.operation_id : null;
    return stateOf("progress", { operationId: id, status: "queued" });
  }
  if (status >= 200 && status < 300) {
    const list = items(body);
    if (!Array.isArray(list) || list.length > 0) return null;
    return query ? stateOf("search", { query }) : stateOf("empty");
  }
  return stateOf("failure", {
    message: typeof error.message === "string" && error.message ? error.message : "Something went wrong.",
    correlationId: typeof body?.correlation_id === "string" ? body.correlation_id : "",
    // Only a read is safe to repeat as it is; a failed write is retried by its screen, if at all.
    retryable: (status === 429 || status >= 500) && SAFE_METHODS.has(method.toUpperCase()),
  });
}
