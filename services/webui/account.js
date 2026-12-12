// The Account page (/app/account): who is signed in, their role, how they signed in, when the
// session ends, Sign out, and, for a local account signed in with its password, changing that
// password (POST /api/v1/session/password).
//
// It reads GET /api/me, and GET /api/v1/session only for a session: Basic and proxy sign-in have
// none, and that endpoint's 401 would end the shell's session. Passwords are never kept in a draft,
// the address or an announcement; leaving with a typed password asks first (canLeave).
//
// Outcomes go through fromOutcome or stateOf to the shared renderer (docs/ui/states.md). See
// docs/ui/workspaces.md.
import { h, uid } from "./components/base.js";
import { fromOutcome, stateOf } from "./states.js";
import { drawField, showError } from "./feed-fields.js";

export const SESSION_PATH = "/api/v1/session";
export const PASSWORD_PATH = "/api/v1/session/password";
const SIGN_IN = "/login.html";
const MIN_PASSWORD = 12;
const ROLE_LABELS = { administrator: "Administrator", listener: "Listener" };

// What each way of signing in means for the page: its words, whether it is a session (so it has
// times and Sign out), and where its password is changed when it is not here.
export const METHODS = Object.freeze({
  password: { label: "Your local account's password, on the sign-in page", session: true, password: "here" },
  oidc: { label: "Your identity provider (OpenID Connect)", session: true, password: "Your password is managed by your identity provider. Change it there." },
  basic: {
    label: "HTTP Basic: your browser sends the admin password with every request",
    session: false,
    password: "This password is admin.password_hash in the configuration file. Change it there; it takes effect after restart.",
    note: "HTTP Basic sign-in is deprecated for the browser and stays only for scripts. Sign in on the sign-in page with a local account instead. There is no session to end: close the browser to sign out.",
  },
  proxy: {
    label: "Your reverse proxy, which tells Podsync who you are",
    session: false,
    password: "Your reverse proxy manages your password. Change it there.",
    note: "There is no Podsync session to end: sign out at your reverse proxy.",
  },
  "": { label: "A sign-in session from before Podsync recorded how", session: true, password: "Sign out, then sign in with your password, to change it here." },
});

const PASSWORD_FIELDS = Object.freeze([
  { name: "current_password", label: "Current password", control: "text", secret: true },
  { name: "new_password", label: "New password", control: "text", secret: true, help: `At least ${MIN_PASSWORD} characters.` },
  { name: "new_password_repeat", label: "Repeat new password", control: "text", secret: true },
]);

/**
 * validatePassword checks the change-password form as the browser can before it is sent.
 * @param {{current_password: string, new_password: string, new_password_repeat: string}} values
 * @returns {Record<string, string>}
 */
export function validatePassword(values) {
  const errors = {};
  if (values.current_password === "") errors.current_password = "Enter your current password.";
  if (values.new_password.length < MIN_PASSWORD) errors.new_password = `Use at least ${MIN_PASSWORD} characters.`;
  else if (values.new_password_repeat !== values.new_password) errors.new_password_repeat = "The new passwords do not match.";
  return errors;
}

/**
 * signOut ends the session, as the account menu and the Account page both do: playback stops
 * first, so nothing protected keeps playing, then the session ends and the browser goes to sign-in.
 * @param {{api: {request: Function}, playback: {stop: Function}, forget?: Function, assign: (url: string) => void}} deps
 */
export async function signOut({ api, playback, forget, assign }) {
  playback.stop();
  forget?.();
  await api.request(SESSION_PATH, { method: "DELETE" });
  assign(SIGN_IN);
}

const when = (iso) => {
  const date = new Date(iso);
  return h("time", { datetime: date.toISOString() }, new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" }).format(date));
};

/**
 * mountAccount draws the Account page and starts loading it.
 * @param {object} ctx
 * @param {{request: Function}} ctx.api
 * @param {{render: Function, clear: Function, announce: Function}} ctx.states the shared renderer
 * @param {string} ctx.role
 * @param {() => void} ctx.signOut the shell's sign-out (signOut above, with the shell's player)
 * @returns {{title: string, heading: Element, page: Element, canLeave: Function, unmount: Function}}
 */
export function mountAccount(ctx) {
  const { api, states } = ctx;
  let mounted = true;
  let changing = false;
  /** @type {Map<string, import("./feed-fields.js").FieldEntry>} */
  const controls = new Map();

  const heading = h("h1", { tabindex: "-1" }, "Your account.");
  const eyebrow = h("p", { class: "ps-eyebrow" }, "Account");
  const status = h("div", { class: "ps-account-status" });
  const body = h("div", { class: "ps-account-body", hidden: true });
  const page = h("div", { class: "ps-page ps-account" }, h("header", { class: "ps-account-head" }, eyebrow, heading), status, body);

  async function load() {
    states.render(stateOf("loading"), { host: status });
    const me = await api.request("/api/me");
    if (!mounted || me.status === 401) return;
    const failed = me.status === 0 ? stateOf("failure", { message: "Podsync could not be reached.", retryable: true }) : fromOutcome(me);
    if (failed) return states.render(failed, { host: status, onAction: (action) => action === "retry" && load() });
    const method = METHODS[me.body.auth_method] ? me.body.auth_method : "";
    let session = null;
    if (METHODS[method].session) {
      const answer = await api.request(SESSION_PATH);
      if (!mounted || answer.status === 401) return;
      const state = answer.status === 0 ? stateOf("failure", { message: "Podsync could not be reached.", retryable: true }) : fromOutcome(answer);
      if (state) return states.render(state, { host: status, onAction: (action) => action === "retry" && load() });
      session = answer.body;
    }
    draw(me.body, method, session);
  }

  function draw(me, method, session) {
    const how = METHODS[method];
    passwordHost.replaceChildren(how.password === "here" ? passwordForm() : h("p", { class: "ps-account-elsewhere" }, how.password));
    const role = ROLE_LABELS[me.role] ?? me.role;
    eyebrow.textContent = `Account / ${role}`;
    status.replaceChildren();
    body.hidden = false;
    body.replaceChildren(
      section(
        "Signed in",
        h(
          "dl",
          { class: "ps-account-facts" },
          fact("Name", me.user),
          fact("Role", role),
          fact("Signed in with", how.label),
          fact("Admin sign-in", me.auth_mode === "proxy" ? "Through a reverse proxy" : "With a password"),
          me.version && fact("Podsync version", me.version),
        ),
      ),
      section(
        "Session",
        session
          ? h(
              "p",
              {},
              "Started ",
              when(session.started_at),
              `. It ends after ${Math.round(session.idle_timeout_seconds / 60)} minutes without use, and at `,
              when(session.expires_at),
              " at the latest.",
            )
          : h("p", {}, how.note),
        how.session && h("div", { class: "ps-state-actions" }, h("button", { type: "button", onclick: () => ctx.signOut() }, "Sign out")),
      ),
      section("Password", passwordHost),
    );
  }

  // --- Changing the password. ---

  const passwordHost = h("div", { class: "ps-account-password" });
  const result = h("div", { class: "ps-account-result" });
  const submitButton = h("button", { type: "submit", class: "ps-primary" }, "Change password");
  const form = h("form", { novalidate: true, "aria-label": "Change password", class: "ps-account-form" });
  form.addEventListener("submit", (event) => {
    event.preventDefault();
    change();
  });
  form.addEventListener("input", (event) => {
    const name = event.target?.getAttribute?.("name");
    if (name && controls.get(name)?.error.hidden === false) showError(controls.get(name), "");
  });

  function passwordForm() {
    controls.clear();
    for (const field of PASSWORD_FIELDS) {
      const entry = drawField(field, { id: uid(`account-${field.name}`) });
      if (field.name === "current_password") entry.control.setAttribute("autocomplete", "current-password");
      controls.set(field.name, entry);
    }
    form.replaceChildren(
      h("p", { class: "ps-muted" }, "Changing it signs this account out everywhere else. You stay signed in here."),
      ...[...controls.values()].map((entry) => entry.wrap),
      result,
      h("div", { class: "ps-state-actions" }, submitButton),
    );
    return form;
  }

  const values = () => Object.fromEntries(PASSWORD_FIELDS.map(({ name }) => [name, controls.get(name)?.control.value ?? ""]));
  const typed = () => Object.values(values()).some((value) => value !== "");

  function showErrors(errors) {
    for (const [name, entry] of controls) showError(entry, errors[name] ?? "");
    const first = PASSWORD_FIELDS.find(({ name }) => errors[name]);
    controls.get(first?.name)?.control.focus();
    return Object.keys(errors).length;
  }

  async function change() {
    if (changing) return;
    result.replaceChildren();
    const current = values();
    if (showErrors(validatePassword(current)) > 0) {
      states.announce("Your password was not changed. Check the fields marked with an error.");
      return;
    }
    changing = true;
    submitButton.disabled = true;
    submitButton.textContent = "Changing…";
    const outcome = await api.request(PASSWORD_PATH, { method: "POST", body: { current_password: current.current_password, new_password: current.new_password } });
    changing = false;
    if (!mounted) return;
    submitButton.disabled = false;
    submitButton.textContent = "Change password";
    if (outcome.status === 401) return;
    if (outcome.ok) {
      for (const entry of controls.values()) entry.control.value = "";
      showErrors({});
      states.render(stateOf("success", { message: "Password changed. Every other session of this account was signed out; you stay signed in here." }));
      return;
    }
    const message = outcome.body?.error?.message ?? "";
    if (outcome.status === 403) {
      showErrors({ current_password: "The current password is wrong." });
      states.announce("Your password was not changed: the current password is wrong.");
      return;
    }
    if (outcome.status === 422 && outcome.body?.error?.fields) {
      showErrors(outcome.body.error.fields);
      states.announce("Your password was not changed. Check the fields marked with an error.");
      return;
    }
    if (outcome.status === 409) {
      // The server says this sign-in's password is managed elsewhere: the form has no use here.
      passwordHost.replaceChildren(h("p", { class: "ps-account-elsewhere" }, message ? `${message[0].toUpperCase()}${message.slice(1)}.` : "This account's password is managed elsewhere."));
      controls.clear();
      return;
    }
    const failure =
      outcome.status === 0
        ? stateOf("failure", { message: "Podsync could not be reached.", intact: "Your password was not changed.", retryable: true })
        : stateOf("failure", { ...withoutKind(fromOutcome(outcome)), intact: "Your password was not changed." });
    states.render(failure, { host: result, onAction: (action) => action === "retry" && change() });
  }

  load();

  return {
    title: "Account",
    heading,
    page,
    // A typed password is never a draft; leaving with one asks.
    canLeave() {
      if (!typed()) return true;
      return states.render(stateOf("dirty", { message: "Your new password has not been saved." })).answer;
    },
    unmount() {
      mounted = false;
    },
  };
}

function section(title, ...content) {
  const id = uid("account-section");
  return h("section", { class: "ps-account-section", "aria-labelledby": id }, h("h2", { id }, title), ...content);
}

function fact(name, value) {
  return h("div", { class: "ps-account-fact" }, h("dt", {}, name), h("dd", {}, value));
}

// withoutKind is a failure state's fields, to build it again with more.
function withoutKind(state) {
  const { kind: _kind, ...fields } = state;
  return Object.fromEntries(Object.entries(fields).filter(([, value]) => value !== null && value !== undefined && value !== ""));
}
