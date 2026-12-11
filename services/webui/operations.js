// Operation progress: follows work the server accepted with a 202 until it ends, by polling
// GET /api/v1/operations/{id}. See docs/ui/states.md, "Operations".
//
// A 202 means accepted, not finished, so a tracked operation starts as queued. Polling starts at
// 1 second and backs off to 10 seconds. It stops at a terminal state, and pauses while the tab is
// hidden. Whenever the browser cannot vouch for the state it last read (the tab was hidden, the
// page was reloaded, or the connection failed) the operation shows as unconfirmed until a fresh
// read succeeds. Nothing here ever shows success the server did not report.
//
// Results go through fromOutcome and stateOf to the renderer (state-view.js), which draws them in
// the shell's one operation center. The clock, timers, visibility and storage are injected.
import { fromOutcome, stateOf } from "./states.js";

const SERVER_STATES = new Set(["queued", "running", "succeeded", "failed", "cancelled"]);
const TERMINAL = new Set(["succeeded", "failed", "cancelled"]);
const STORAGE_PREFIX = "podsync.operations:";

export const UNKNOWN_OUTCOME = "Podsync no longer has a record of this operation, perhaps because it restarted. Its outcome is unknown.";

// isRetry checks a stored retry before it is trusted: only an API request is ever repeated.
const isRetry = (r) => typeof r?.method === "string" && typeof r?.path === "string" && r.path.startsWith("/api/");

/**
 * nextDelay is how long to wait, in seconds, before poll number attempt (from 0): 1, 2, 4, 8,
 * then 10 from then on.
 * @param {number} attempt
 */
export function nextDelay(attempt) {
  return Math.min(2 ** attempt, 10);
}

/**
 * @typedef {object} Tracked
 * @property {string} id
 * @property {string} label
 * @property {string} state server state, or "unconfirmed" while the browser cannot vouch for it
 * @property {number | null} progress share done, 0 to 1, as the server last reported it
 * @property {string} [error] why it failed, or why its outcome is unknown
 * @property {boolean} offline the last read failed for want of a connection
 * @property {boolean} polling the browser still expects a newer state
 * @property {Retry | null} retry the original request, set only when repeating it is safe
 *
 * A request that is safe to send again. It is data, not a function, so it survives a reload. It
 * holds no body, so nothing sensitive is stored.
 * @typedef {{method: string, path: string}} Retry
 */

/**
 * stateFor is the shared state that shows a tracked operation.
 * @param {Tracked} op
 */
export function stateFor(op) {
  const progress = typeof op.progress === "number" ? op.progress * 100 : undefined;
  if (op.offline) return stateOf("offlinejob", { operationId: op.id, label: op.label, progress });
  return stateOf("progress", {
    operationId: op.id,
    label: op.label,
    status: op.state,
    progress,
    error: op.error || undefined,
    retryable: op.state === "failed" && op.retry ? true : undefined,
  });
}

/**
 * createOperations tracks operations and keeps their states drawn.
 * @param {object} options
 * @param {{request: Function}} options.api api.js
 * @param {{render: Function, removeOperation: (id: string) => void, clear: (key: string) => void}} options.view state-view.js
 * @param {{setTimeout: Function, clearTimeout: Function}} [options.timers]
 * @param {{visibilityState: string, addEventListener: Function}} [options.visibility] the document
 * @param {Storage} [options.storage] sessionStorage: tracked operations survive a reload
 */
export function createOperations({ api, view, timers = globalThis, visibility = globalThis.document, storage = globalThis.sessionStorage }) {
  /** @type {Map<string, Tracked & {attempt: number, timer: any, inflight: boolean}>} */
  const ops = new Map();
  const finishListeners = new Set();
  let storageKey = null; // per account, so another account never sees these labels

  const hidden = () => visibility?.visibilityState === "hidden";

  visibility?.addEventListener("visibilitychange", () => {
    if (hidden()) {
      for (const op of ops.values()) cancelTimer(op);
      return;
    }
    // While hidden nothing was read, so what is on screen is not confirmed.
    for (const op of ops.values()) {
      if (!op.polling) continue;
      op.state = "unconfirmed";
      op.attempt = 0;
      draw(op);
      pollSoon(op, 0);
    }
  });

  function save() {
    if (!storageKey) return;
    const kept = [...ops.values()].filter((op) => op.polling).map(({ id, label, retry }) => (retry ? { id, label, retry } : { id, label }));
    try {
      if (kept.length) storage?.setItem(storageKey, JSON.stringify(kept));
      else storage?.removeItem(storageKey);
    } catch {
      // Storage can be full or disabled. Tracking goes on; only a reload loses it.
    }
  }

  function load() {
    try {
      const list = JSON.parse(storage?.getItem(storageKey) ?? "[]");
      if (!Array.isArray(list)) return [];
      return list
        .filter((o) => typeof o?.id === "string" && o.id && typeof o?.label === "string" && o.label)
        .map(({ id, label, retry }) => ({ id, label, retry: isRetry(retry) ? { method: retry.method, path: retry.path } : null }));
    } catch {
      return [];
    }
  }

  function draw(op) {
    view.render(stateFor(op), { onAction: (action) => act(op.id, action) });
    if (![...ops.values()].some((o) => o.offline)) view.clear("offlinejob");
  }

  function act(id, action) {
    const op = ops.get(id);
    if (!op) return;
    if (action === "dismiss") dismiss(id);
    else if (action === "retry" && op.state === "failed" && op.retry) repeat(op);
    else if (action === "retry" && op.polling) {
      // "Reconnect and check" on the lost-connection banner: read now.
      op.attempt = 0;
      pollSoon(op, 0);
    }
  }

  // repeat sends a failed operation's original request again. Accepted, the new operation takes the
  // old one's place; refused, the old row says why.
  async function repeat(op) {
    const { method, path } = op.retry;
    const outcome = await api.request(path, { method });
    if (ops.get(op.id) !== op) return;
    const state = fromOutcome(outcome);
    if (state?.kind === "progress" && state.operationId) {
      dismiss(op.id);
      track(state.operationId, op.label, { retry: op.retry });
      return;
    }
    if (state?.kind === "auth" || state?.kind === "combined") return;
    op.error = `Retry failed: ${state?.message ?? "Podsync did not accept the request."}`;
    draw(op);
  }

  function cancelTimer(op) {
    if (op.timer !== null) timers.clearTimeout(op.timer);
    op.timer = null;
  }

  function pollSoon(op, seconds) {
    cancelTimer(op);
    if (!op.polling || op.inflight || hidden()) return;
    op.timer = timers.setTimeout(() => poll(op), seconds * 1000);
  }

  async function poll(op) {
    op.timer = null;
    if (ops.get(op.id) !== op || hidden()) return;
    op.inflight = true;
    const outcome = await api.request(`/api/v1/operations/${encodeURIComponent(op.id)}`);
    op.inflight = false;
    if (ops.get(op.id) !== op) return; // dismissed, or the session ended, while waiting
    read(op, outcome);
    if (op.polling) {
      draw(op);
      pollSoon(op, nextDelay(op.attempt++));
    } else {
      save();
      draw(op);
      if (TERMINAL.has(op.state)) for (const listener of [...finishListeners]) listener({ id: op.id, label: op.label, state: op.state });
    }
  }

  // read applies a poll's outcome to op.
  function read(op, outcome) {
    const state = fromOutcome(outcome, { job: { operationId: op.id, label: op.label, progress: typeof op.progress === "number" ? op.progress * 100 : undefined } });
    const body = outcome.body;
    if (!state && SERVER_STATES.has(body?.state)) {
      op.state = body.state;
      op.offline = false;
      op.progress = typeof body.progress === "number" ? Math.min(Math.max(body.progress, 0), 1) : null;
      op.error = typeof body.error === "string" ? body.error : "";
      if (typeof body.label === "string" && body.label) op.label = body.label;
      op.polling = !TERMINAL.has(op.state);
      return;
    }
    if (state?.kind === "auth" || state?.kind === "combined") return; // the shell ends the session
    op.state = "unconfirmed";
    if (state?.kind === "offlinejob") {
      op.offline = true;
      return;
    }
    op.offline = false;
    if (!state || (state.kind === "failure" && state.retryable)) return; // try again later
    // The server answered, but not with this operation: 404 after a restart, or a refusal.
    op.polling = false;
    op.error = outcome.status === 404 ? UNKNOWN_OUTCOME : `${state.message ?? "Podsync refused to report this operation."} Its outcome is unknown.`;
  }

  /**
   * track starts following an operation the server accepted. retry, when given, is the original
   * request; pass it only when sending that request again is safe.
   * @param {string} id
   * @param {string} label
   * @param {{retry?: Retry | null}} [options]
   */
  function track(id, label, { retry = null } = {}) {
    const known = ops.get(id);
    if (known) {
      known.retry = retry ?? known.retry;
      draw(known);
      return;
    }
    add({ id, label, state: "queued", retry });
  }

  function add({ id, label, state, retry = null }) {
    const op = { id, label, state, progress: null, error: "", offline: false, polling: true, retry, attempt: 0, timer: null, inflight: false };
    ops.set(id, op);
    save();
    draw(op);
    // A just-accepted operation waits a second; one restored after a reload is read at once.
    pollSoon(op, state === "queued" ? nextDelay(op.attempt++) : 0);
  }

  /**
   * restore picks up, as unconfirmed, the operations this account tracked before a reload.
   * @param {string} user
   */
  function restore(user) {
    storageKey = STORAGE_PREFIX + user;
    for (const { id, label, retry } of load()) {
      if (!ops.has(id)) add({ id, label, state: "unconfirmed", retry });
    }
  }

  /** dismiss stops following an operation and takes it off the screen. */
  function dismiss(id) {
    const op = ops.get(id);
    if (!op) return;
    cancelTimer(op);
    ops.delete(id);
    save();
    view.removeOperation(id);
    if (![...ops.values()].some((o) => o.offline)) view.clear("offlinejob");
  }

  /** stop forgets everything in memory when the session ends. Storage keeps the IDs for restore. */
  function stop() {
    for (const op of ops.values()) cancelTimer(op);
    ops.clear();
    storageKey = null;
  }

  const list = () => [...ops.values()].map(({ id, label, state, progress, error, offline, polling }) => ({ id, label, state, progress, error, offline, polling }));

  /**
   * onFinish calls listener({id, label, state}) each time a poll reads that an operation ended
   * (succeeded, failed or cancelled), so a screen can reload what it changed. It returns the
   * function that stops the calls.
   * @param {(op: {id: string, label: string, state: string}) => void} listener
   */
  function onFinish(listener) {
    finishListeners.add(listener);
    return () => finishListeners.delete(listener);
  }

  return { track, restore, dismiss, stop, list, onFinish };
}
