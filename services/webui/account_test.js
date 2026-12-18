import { change, mount, reset } from "./components/testing/dom.js";
import "./components/app-shell.js";
import { createStateView } from "./state-view.js";
import { mountAccount, signOut, validatePassword } from "./account.js";
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);

// Test data: GET /api/me and GET /api/v1/session as services/admin gives them.
const ME = { user: "ada", role: "administrator", auth_mode: "password", version: "v3.0.0", auth_method: "password" };
const SESSION = { user: "ada", role: "administrator", method: "password", started_at: "2026-12-12T09:00:00Z", expires_at: "2026-12-12T21:00:00Z", idle_timeout_seconds: 1800 };
const CURRENT = "the old long password";
const NEXT = "a brand new passphrase";

const ok = (body, method = "GET") => ({ status: 200, ok: true, method, body });
const apiError = (status, kind, message, extra = {}) => ({ status, ok: false, method: "POST", body: { error: { kind, message, ...extra }, correlation_id: "corr-1" } });

function setup({ me = ME, answers = {} } = {}) {
  const queues = {
    "GET /api/me": [ok(me)],
    "GET /api/v1/session": [ok(SESSION)],
    "POST /api/v1/session/password": [{ status: 204, ok: true, method: "POST", body: null }],
    ...answers,
  };
  const calls = [];
  const api = {
    request: async (path, { method = "GET", body } = {}) => {
      const key = `${method} ${path}`;
      calls.push({ key, body });
      const queue = queues[key] ?? [{ status: 404, ok: false, method, body: null }];
      return queue.length > 1 ? queue.shift() : queue[0];
    },
  };
  const shell = mount("ps-app-shell");
  const states = createStateView({ shell, location: { pathname: "/app/account", search: "" } });
  let signedOut = 0;
  const view = mountAccount({ api, states, role: me.role, signOut: () => signedOut++ });
  shell.stage.append(view.page);
  return { shell, view, page: view.page, calls, signedOut: () => signedOut, said: () => shell.announcer.textContent };
}

const settle = async () => {
  for (let i = 0; i < 5; i++) await new Promise((resolve) => setTimeout(resolve, 0));
};
const control = (page, name) => page.querySelectorAll("[name]").find((el) => el.getAttribute("name") === name);
const fill = (page, name, value) => change(control(page, name), value);
const button = (root, text) => root.querySelectorAll("button").find((b) => b.textContent.trim() === text);
const errorOf = (page, name) => {
  const field = page.querySelectorAll("[data-field]").find((el) => el.getAttribute("data-field") === name);
  const error = field.querySelector(".ps-field-error");
  return error.hidden ? "" : error.textContent;
};
const fact = (page, name) => page.querySelectorAll(".ps-account-fact").find((row) => row.querySelector("dt").textContent === name)?.querySelector("dd").textContent;

async function fillForm(page, { current = CURRENT, next = NEXT, repeat = next } = {}) {
  fill(page, "current_password", current);
  fill(page, "new_password", next);
  fill(page, "new_password_repeat", repeat);
  page.querySelector(".ps-account-form").requestSubmit();
  await settle();
}

test("a local session shows who, how, until when, Sign out and the password form", async () => {
  const { page, view, calls, signedOut } = setup();
  assert.equal(view.title, "Account");
  assert.ok(page.querySelector("ps-skeleton"), "loading first");
  await settle();
  assert.deepEqual(calls.map((c) => c.key), ["GET /api/me", "GET /api/v1/session"]);
  assert.equal(fact(page, "Name"), "ada");
  assert.equal(fact(page, "Role"), "Administrator");
  assert.match(fact(page, "Signed in with"), /local account's password/);
  assert.equal(page.querySelector(".ps-eyebrow").textContent, "Account / Administrator");
  assert.equal(fact(page, "Podsync version"), "v3.0.0");
  const times = page.querySelectorAll("time").map((t) => t.getAttribute("datetime"));
  assert.deepEqual(times, ["2026-12-12T09:00:00.000Z", "2026-12-12T21:00:00.000Z"]);
  assert.ok(page.textContent.includes("ends after 30 minutes without use"));
  assert.equal(control(page, "current_password").getAttribute("autocomplete"), "current-password");
  assert.equal(control(page, "new_password").getAttribute("autocomplete"), "new-password");
  assert.equal(control(page, "new_password").getAttribute("type"), "password");
  button(page, "Sign out").click();
  assert.equal(signedOut(), 1);
});

test("an identity provider session has times and Sign out, and its password is managed there", async () => {
  const { page } = setup({ me: { ...ME, auth_method: "oidc" }, answers: { "GET /api/v1/session": [ok({ ...SESSION, method: "oidc" })] } });
  await settle();
  assert.match(fact(page, "Signed in with"), /identity provider/);
  assert.ok(button(page, "Sign out"));
  assert.equal(control(page, "current_password"), undefined, "no password form");
  assert.ok(page.textContent.includes("managed by your identity provider"));
});

for (const [method, words, where] of [
  ["basic", /HTTP Basic/, /admin\.password_hash/],
  ["proxy", /reverse proxy/, /reverse proxy manages your password/],
]) {
  test(`${method} sign-in has no session: no session request, no Sign out, no password form`, async () => {
    const { page, calls } = setup({ me: { ...ME, version: "", auth_method: method, auth_mode: method === "proxy" ? "proxy" : "password" } });
    await settle();
    assert.deepEqual(calls.map((c) => c.key), ["GET /api/me"], "GET /api/v1/session would answer 401 and end the shell's session");
    assert.match(fact(page, "Signed in with"), words);
  assert.equal(fact(page, "Admin sign-in"), method === "proxy" ? "Through a reverse proxy" : "With a password");
    assert.equal(button(page, "Sign out"), undefined);
    assert.equal(control(page, "current_password"), undefined);
    assert.match(page.textContent, where);
    assert.equal(fact(page, "Podsync version"), undefined, "a build without a version shows no version row");
  });
}

test("a listener with a local session sees their role and can change their password", async () => {
  const { page } = setup({ me: { ...ME, user: "lin", role: "listener" }, answers: { "GET /api/v1/session": [ok({ ...SESSION, user: "lin", role: "listener" })] } });
  await settle();
  assert.equal(fact(page, "Role"), "Listener");
  assert.ok(control(page, "current_password"));
});

test("a session from before methods were recorded says so and offers no form", async () => {
  const { page } = setup({ me: { ...ME, auth_method: "" } });
  await settle();
  assert.ok(button(page, "Sign out"));
  assert.equal(control(page, "current_password"), undefined);
  assert.ok(page.textContent.includes("Sign out, then sign in with your password"));
});

test("the form checks what the browser can before sending", () => {
  assert.deepEqual(validatePassword({ current_password: "", new_password: "short", new_password_repeat: "short" }), {
    current_password: "Enter your current password.",
    new_password: "Use at least 12 characters.",
  });
  assert.deepEqual(validatePassword({ current_password: CURRENT, new_password: NEXT, new_password_repeat: "nope" }), { new_password_repeat: "The new passwords do not match." });
  assert.deepEqual(validatePassword({ current_password: CURRENT, new_password: NEXT, new_password_repeat: NEXT }), {});
});

test("a short new password is caught in place, focused, and nothing is sent", async () => {
  const { page, calls, said } = setup();
  await settle();
  await fillForm(page, { next: "short", repeat: "short" });
  assert.equal(errorOf(page, "new_password"), "Use at least 12 characters.");
  assert.equal(document.activeElement, control(page, "new_password"));
  assert.equal(said(), "Your password was not changed. Check the fields marked with an error.");
  assert.ok(!calls.some((c) => c.key === "POST /api/v1/session/password"));
});

test("success sends only the two passwords, clears the fields and says other sessions ended", async () => {
  const { page, calls, shell, view } = setup();
  await settle();
  await fillForm(page);
  assert.deepEqual(calls.at(-1), { key: "POST /api/v1/session/password", body: { current_password: CURRENT, new_password: NEXT } });
  for (const name of ["current_password", "new_password", "new_password_repeat"]) assert.equal(control(page, name).value, "");
  const notice = shell.notices.textContent;
  assert.ok(notice.includes("Password changed. Every other session of this account was signed out; you stay signed in here."));
  assert.ok(!notice.includes(NEXT) && !shell.announcer.textContent.includes(NEXT), "no password is announced");
  assert.equal(view.canLeave(), true);
});

test("a wrong current password is shown on that field and the session stays", async () => {
  const { page, said } = setup({ answers: { "POST /api/v1/session/password": [apiError(403, "forbidden", "the current password is wrong")] } });
  await settle();
  await fillForm(page);
  assert.equal(errorOf(page, "current_password"), "The current password is wrong.");
  assert.equal(document.activeElement, control(page, "current_password"));
  assert.equal(said(), "Your password was not changed: the current password is wrong.");
  assert.equal(control(page, "new_password").value, NEXT, "the new password stays typed");
  assert.equal(page.querySelector("ps-empty-state"), null, "not the permission page");
});

test("the server's field errors land on their fields", async () => {
  const invalid = apiError(422, "invalid", "the password was not changed", { fields: { new_password: "the admin password must be at least 12 characters" } });
  const { page } = setup({ answers: { "POST /api/v1/session/password": [invalid] } });
  await settle();
  await fillForm(page);
  assert.equal(errorOf(page, "new_password"), "the admin password must be at least 12 characters");
});

test("a lockout is a failure with the server's reason and its reference, without Try again", async () => {
  const locked = apiError(429, "rate_limited", "too many failed sign-ins for this account; try again later");
  const { page } = setup({ answers: { "POST /api/v1/session/password": [locked] } });
  await settle();
  await fillForm(page);
  const result = page.querySelector(".ps-account-result");
  assert.ok(result.textContent.includes("too many failed sign-ins"));
  assert.ok(result.textContent.includes("corr-1"));
  assert.ok(result.textContent.includes("try again later. Your password was not changed."), "a full stop joins the reason and what is intact");
  assert.equal(button(result, "Try again"), undefined);
});

test("managed elsewhere hides the form and says where", async () => {
  const managed = apiError(409, "conflict", "this account's password is managed elsewhere: change it with your identity provider");
  const { page } = setup({ answers: { "POST /api/v1/session/password": [managed] } });
  await settle();
  await fillForm(page);
  assert.equal(page.querySelector(".ps-account-form"), null);
  assert.ok(page.textContent.includes("This account's password is managed elsewhere: change it with your identity provider."));
});

test("without a connection the fields stay and Try again sends again", async () => {
  const { page, calls } = setup({ answers: { "POST /api/v1/session/password": [{ status: 0, ok: false, method: "POST", body: null }, { status: 204, ok: true, method: "POST", body: null }] } });
  await settle();
  await fillForm(page);
  const result = page.querySelector(".ps-account-result");
  assert.ok(result.textContent.includes("Podsync could not be reached."));
  assert.equal(control(page, "current_password").value, CURRENT);
  button(result, "Try again").click();
  await settle();
  assert.equal(calls.filter((c) => c.key === "POST /api/v1/session/password").length, 2);
  assert.equal(control(page, "current_password").value, "");
});

test("leaving with a typed password asks first", async () => {
  const { page, shell, view } = setup();
  await settle();
  assert.equal(view.canLeave(), true);
  assert.equal(view.draft, undefined, "a password is never a draft");
  fill(page, "current_password", CURRENT);
  const asked = view.canLeave();
  const dialog = shell.querySelector("ps-confirm");
  assert.ok(dialog.textContent.includes("Your new password has not been saved."));
  button(dialog, "Keep editing").click();
  assert.equal(await asked, false);
});

test("a failed load is a failure with Retry", async () => {
  const failed = { status: 503, ok: false, method: "GET", body: { error: { kind: "unavailable", message: "store offline" }, correlation_id: "c-9" } };
  const { page, calls } = setup({ answers: { "GET /api/v1/session": [failed, ok(SESSION)] } });
  await settle();
  assert.ok(page.textContent.includes("store offline"));
  button(page, "Try again").click();
  await settle();
  assert.equal(fact(page, "Name"), "ada");
  assert.equal(calls.length, 4);
});

test("Sign out stops playback before the session ends, then goes to sign-in", async () => {
  const order = [];
  await signOut({
    api: { request: async (path, { method }) => order.push(`${method} ${path}`) },
    playback: { stop: () => order.push("stop playback") },
    forget: () => order.push("forget back links"),
    assign: (url) => order.push(`go ${url}`),
  });
  assert.deepEqual(order, ["stop playback", "forget back links", "DELETE /api/v1/session", "go /login.html"]);
});
