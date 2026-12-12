// The central renderer for the shared states (states.js). Screens never draw a state themselves:
// they report an outcome, fromOutcome turns it into a state, and render draws it here, with
// catalogue components only. See docs/ui/states.md.
import { h } from "./components/base.js";
import "./components/skeleton.js";
import "./components/empty-state.js";
import "./components/error-panel.js";
import "./components/notice.js";
import "./components/confirm.js";
import "./components/operation-center.js";
import { statusInfo } from "./components/status-label.js";
import { STATES } from "./states.js";

const SIGN_IN = "/login.html";
const LIBRARY = "/app/";

/**
 * createStateView draws states into a ps-app-shell.
 * @param {{shell: {stage: Element, contextBar: Element, notices: Element, announcer: Element, append: Function},
 *   location?: {pathname: string, search: string}}} options
 */
export function createStateView({ shell, location = globalThis.location }) {
  let confirm = null;
  let accepted = 0;
  const actions = new Map(); // operation id → onAction of the state that showed it

  const announce = (text) => {
    shell.announcer.textContent = text;
  };

  // notice puts node in the notice area as the one element for key, replacing the previous one.
  // It reports whether an element with the same text was already there.
  function notice(key, node) {
    const old = shell.notices.querySelector(`[data-state="${key}"]`);
    node.setAttribute("data-state", key);
    shell.notices.insertBefore(node, old);
    // Compared once both are drawn: a component draws its words when it is attached.
    const same = old?.textContent === node.textContent;
    old?.remove();
    return same;
  }

  const center = () => shell.notices.querySelector('[data-state="operations"]');

  // upsert puts op in the shell's one operation center, in its place when it is already listed.
  // A new center's first list is announced here; after that the center announces its own changes.
  // Retry and Dismiss on a row go to the onAction of the state that showed it.
  function upsert(op, onAction) {
    let el = center();
    const created = !el;
    if (created) {
      el = make("ps-operation-center", { label: "Background operations" });
      el.setAttribute("data-state", "operations");
      el.addEventListener("ps-retry", (event) => actions.get(event.detail.id)?.("retry"));
      el.addEventListener("ps-dismiss", (event) => actions.get(event.detail.id)?.("dismiss"));
      shell.notices.append(el);
    }
    actions.set(op.id, onAction);
    const listed = el.operations.some((o) => o.id === op.id);
    el.operations = listed ? el.operations.map((o) => (o.id === op.id ? op : o)) : [...el.operations, op];
    if (created) announce(`${op.label}: ${statusInfo(op.state).text}.`);
  }

  // removeOperation takes one operation out of the center, and the center away when it is empty.
  function removeOperation(id) {
    actions.delete(id);
    const el = center();
    if (!el) return;
    const rest = el.operations.filter((o) => o.id !== id);
    if (rest.length === 0) el.remove();
    else el.operations = rest;
  }

  function dialog() {
    if (!confirm) {
      confirm = make("ps-confirm");
      shell.append(confirm);
    }
    return confirm;
  }

  const signInHref = () => `${SIGN_IN}?next=${encodeURIComponent(location.pathname + location.search)}`;

  /**
   * render draws a state. Inline states replace the children of host (the stage by default);
   * banners, toasts and operations go to the shell's notice area; dialogs ask with ps-confirm.
   * onAction(action) receives the user's choice of a state's action: "primary" (empty), "clear"
   * (search), "retry", "review" (conflict) or "resume" (auth, combined).
   * @param {import("./states.js").State} state
   * @param {{host?: Element, onAction?: (action: string) => void}} [options]
   * @returns {{heading: Element | null, focus: Element | null, answer?: Promise<boolean>}}
   */
  function render(state, { host = shell.stage, onAction = () => {} } = {}) {
    const spec = STATES[state.kind];
    if (spec.hidesProtected) shell.contextBar.replaceChildren();
    if (spec.endsSession) {
      shell.notices.replaceChildren();
      actions.clear();
      confirm?.close();
    }
    const view = VIEWS[state.kind](state, spec, { onAction, signInHref, nextAccepted: () => ++accepted });

    if (spec.placement === "dialog") return { heading: null, focus: null, answer: dialog().open(view.question) };
    if (spec.placement === "operation") {
      upsert(view.operation, onAction);
      if (view.banner && !notice(state.kind, view.banner)) announce(view.announcement);
      return { heading: null, focus: null };
    }
    if (spec.placement === "banner") {
      // A banner that is already showing the same words is not announced again.
      if (!notice(state.kind, view.node)) announce(view.announcement);
      return { heading: null, focus: null };
    }
    if (spec.placement === "toast") {
      notice("toast", view.node);
      announce(view.announcement);
      dismissLater(view.node);
      return { heading: null, focus: null };
    }
    const node = h("div", { class: "ps-state", "data-state": state.kind }, view.node);
    host.replaceChildren(node);
    if (spec.politeness === "polite") announce(view.announcement);
    view.focus?.focus();
    return { heading: view.heading ?? null, focus: view.focus ?? null };
  }

  // clear removes a state from the notice area: a banner kind, "toast" or "operations".
  function clear(key) {
    shell.notices.querySelector(`[data-state="${key}"]`)?.remove();
    if (key === "operations") actions.clear();
  }

  return { render, clear, announce, removeOperation };
}

// A toast leaves on its own after a while, or when dismissed.
const TOAST_SECONDS = 10;

function dismissLater(node) {
  node.addEventListener("ps-dismiss", () => node.remove());
  const timer = setTimeout(() => node.remove(), TOAST_SECONDS * 1000);
  timer.unref?.();
}

// make creates a catalogue component and sets its properties. Properties, not attributes, so a
// false boolean such as dismissible is not mistaken for an absent one.
function make(tag, props = {}) {
  const el = globalThis.document.createElement(tag);
  for (const [name, value] of Object.entries(props)) if (value !== undefined) el[name] = value;
  return el;
}

// Helpers for the views.
const button = (label, onclick, primary = false) => h("button", { type: "button", class: primary ? "ps-primary" : null, onclick }, label);
const actions = (...items) => h("div", { class: "ps-state-actions" }, items);

function banner(tone, message, ...items) {
  const node = make("ps-notice", { kind: "banner", tone, message, dismissible: false });
  return h("div", { class: "ps-state-banner" }, node, items.filter(Boolean).length ? actions(...items) : null);
}

function emptyState(heading, message, action, onAction) {
  const node = make("ps-empty-state", { heading, message, action });
  node.addEventListener("ps-action", () => onAction(action === "Clear filters" ? "clear" : "primary"));
  return node;
}

// statePage is a whole page for a state that replaces a workspace: its own h1, the explanation,
// and the way on.
function statePage(spec, message, ...items) {
  const heading = h("h1", { tabindex: "-1" }, spec.title);
  const node = h("div", { class: "ps-page" }, heading, make("ps-empty-state", { heading: spec.headline, message }), actions(...items));
  return { node, heading };
}

const minutes = (secs) => {
  if (secs < 60) return `${secs} second${secs === 1 ? "" : "s"}`;
  const m = Math.round(secs / 60);
  return `${m} minute${m === 1 ? "" : "s"}`;
};

// One view per state: what to draw and what to announce.
const VIEWS = {
  loading: (s) => {
    const label = s.label ? `Loading ${s.label}` : "Loading";
    return { node: make("ps-skeleton", { label }), announcement: `${label}…` };
  },

  empty: (s, spec, { onAction }) => {
    const heading = s.heading ?? spec.headline;
    return { node: emptyState(heading, s.message ?? spec.message, s.action, onAction), announcement: heading };
  },

  search: (s, spec, { onAction }) => {
    const found = s.query ? `No results for “${s.query}”.` : "No results match the current filters.";
    return { node: emptyState(spec.headline, `${found} Try another search or clear the filters.`, "Clear filters", onAction), announcement: found };
  },

  offline: (s, spec, { onAction }) => {
    const since = s.lastConnected ? ` Last successful connection: ${s.lastConnected}.` : "";
    const message = `${spec.headline}. ${spec.message}${since}`;
    return { node: banner("warning", message, button("Retry connection", () => onAction("retry"))), announcement: `${spec.headline}. Changes cannot be saved.` };
  },

  degraded: (s, spec) => {
    const message = `${spec.headline}: ${s.capabilities.join(", ")}. Everything else keeps working.`;
    const evidence = s.evidenceHref && h("a", { href: s.evidenceHref }, "View processing evidence");
    return { node: banner("warning", message, evidence), announcement: message };
  },

  auth: (s, spec, { onAction, signInHref }) => {
    const signIn = h("a", { class: "ps-button-link ps-primary", href: signInHref() }, "Sign in");
    const page = statePage(spec, spec.message, signIn, button("Continue after signing in", () => onAction("resume")));
    return { ...page, focus: signIn, announcement: `${spec.title}. ${spec.headline}.` };
  },

  combined: (s, spec, { onAction, signInHref }) => {
    // Signing in here would reload the page and lose the draft, so sign-in opens a new tab and
    // Continue picks the session up in this one.
    const signIn = h("a", { class: "ps-button-link ps-primary", href: signInHref(), target: "_blank", rel: "noopener" }, "Sign in (opens a new tab)");
    const page = statePage(spec, spec.message, signIn, button("Continue after signing in", () => onAction("resume")));
    return { ...page, focus: signIn, announcement: `${spec.title}. ${spec.headline}.` };
  },

  permission: (s, spec) => {
    const page = statePage(spec, s.message ?? spec.message, h("a", { class: "ps-button-link", href: LIBRARY }, "Go to the Library"));
    return { ...page, announcement: `${spec.title}. ${spec.headline}.` };
  },

  maintenance: (s, spec, { onAction }) => {
    const timing = s.retryAfter === undefined ? "" : ` The server suggests checking again in ${minutes(s.retryAfter)}.`;
    const message = `${spec.headline}. ${s.message ?? spec.message}${timing}`;
    return { node: banner("warning", message, button("Check status", () => onAction("retry"))), announcement: message };
  },

  dirty: (s, spec) => ({
    question: {
      title: spec.title,
      message: `${s.message ?? spec.message} ${spec.headline}`,
      confirmLabel: "Discard changes",
      cancelLabel: "Keep editing",
      destructive: true,
    },
  }),

  conflict: (s, spec, { onAction }) => {
    const revisions = s.baseRevision
      ? `Your draft is based on revision ${s.baseRevision}; the server has revision ${s.serverRevision}.`
      : `The server has revision ${s.serverRevision}.`;
    const message = `${spec.headline}. ${revisions} Your draft is kept. Compare it with the newer values before saving again.`;
    return { node: banner("warning", message, button("Compare revisions", () => onAction("review"), true)), announcement: `${spec.headline}. Your draft is kept.` };
  },

  progress: (s, spec, { nextAccepted }) => ({
    operation: {
      id: s.operationId ?? `accepted-${nextAccepted()}`,
      label: s.label ?? spec.title,
      state: s.status ?? "queued",
      progress: s.progress,
      error: s.error,
      retryable: s.retryable === true,
    },
  }),

  destructive: (s) => ({
    question: { title: `${s.action}?`, message: `${s.impact} This cannot be undone.`, confirmLabel: s.action, cancelLabel: "Cancel", destructive: true },
  }),

  success: (s) => ({ node: make("ps-notice", { kind: "toast", tone: "success", message: s.message }), announcement: s.message }),

  failure: (s, spec, { onAction }) => {
    // The reason may end without a full stop, as a server message does; the sentence after it needs one.
    const message = s.intact ? `${/[.!?]$/.test(s.message.trimEnd()) ? s.message : `${s.message.trimEnd()}.`} ${s.intact}` : s.message;
    const node = make("ps-error-panel", { message, correlationId: s.correlationId ?? "", retryable: s.retryable === true });
    node.addEventListener("ps-retry", () => onAction("retry"));
    return { node };
  },

  offlinejob: (s, spec, { onAction, nextAccepted }) => {
    const label = s.label ?? STATES.progress.title;
    const last = s.progress === undefined ? "" : ` Last acknowledged progress: ${Math.round(s.progress)}%.`;
    const message = `Connection lost during ${label}.${last} Its current status is unknown until the connection is back.`;
    return {
      operation: { id: s.operationId ?? `accepted-${nextAccepted()}`, label, state: "unconfirmed" },
      banner: banner("warning", message, button("Reconnect and check", () => onAction("retry"))),
      announcement: message,
    };
  },
};
