import { change, mount, reset } from "./components/testing/dom.js";
import "./components/app-shell.js";
import { createStateView } from "./state-view.js";
import { ADMINISTRATOR, LISTENER } from "./routes.js";
import { FIELDS, mountSetup, placeIssues, setupDocument, validateStep } from "./setup.js";
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);

// Test data: the starter configuration GET /api/config gives on a first run (cmd/podsync
// bootstrap.go), and the answers of the endpoints the old setup view used.
const DOCUMENT = {
  admin: { enabled: true, bind_address: "127.0.0.1", auth: "password", password_hash: "__podsync_secret_unchanged__" },
  tokens: { youtube: "__podsync_secret_unchanged__" },
};
const CONFIG = { path: "/srv/podsync/config.toml", format: "toml", version: "aaaaaaaaaaaaaaaa1", document: DOCUMENT };
const PASSWORD = "correct horse battery";
const HASH = "$2a$10$abcdefghijklmnopqrstuv";

const ok = (body, method = "GET") => ({ status: 200, ok: true, method, body });

function setup({ role = ADMINISTRATOR, me = { setup: true, files: true }, search = "", draft = null, answers = {} } = {}) {
  const queues = {
    "GET /api/config": [ok(CONFIG)],
    "POST /api/password-hash": [ok({ hash: HASH }, "POST")],
    "POST /api/rumble-cookies": [ok({ path: "/srv/podsync/secrets/rumble-cookies.txt", cookies: 3, expired: 1 }, "POST")],
    "PUT /api/config": [ok({ version: "bbbbbbbbbbbbbbbb2" }, "PUT")],
    ...answers,
  };
  const calls = [];
  const api = {
    request: async (path, { method = "GET", body } = {}) => {
      const key = `${method} ${path}`;
      calls.push({ key, body });
      const queue = queues[key] ?? [{ status: 404, ok: false, method, body: null }];
      const reply = queue.length > 1 ? queue.shift() : queue[0];
      return typeof reply === "function" ? reply({ body }) : reply;
    },
  };
  const shell = mount("ps-app-shell");
  const states = createStateView({ shell, location: { pathname: "/app/setup", search } });
  const pushed = [];
  const replaced = [];
  const navigated = [];
  const view = mountSetup({ api, states, role, me, search, draft, push: (s) => pushed.push(s), replace: (s) => replaced.push(s), navigate: (p) => navigated.push(p) });
  shell.stage.append(view.page);
  return { shell, view, page: view.page, calls, pushed, replaced, navigated, said: () => shell.announcer.textContent };
}

const settle = async () => {
  for (let i = 0; i < 6; i++) await new Promise((resolve) => setTimeout(resolve, 0));
};
const control = (page, name) => page.querySelectorAll("[name]").find((el) => el.getAttribute("name") === name);
const fill = (page, name, value) => change(control(page, name), value);
const visibleStep = (page) => page.querySelectorAll("section[data-step]").find((s) => !s.hidden)?.getAttribute("data-step");
const button = (root, text) => root.querySelectorAll("button").find((b) => b.textContent.trim() === text);
const errorOf = (page, name) => {
  const field = page.querySelectorAll("[data-field]").find((el) => el.getAttribute("data-field") === name);
  const error = field.querySelector(".ps-field-error");
  return error.hidden ? "" : error.textContent;
};
const submit = async (page) => {
  page.querySelector("form").requestSubmit();
  await settle();
};
const chooseCookies = (page) => {
  const input = control(page, "rumble_cookies");
  input.files = [new File(["# Netscape HTTP Cookie File\n"], "cookies.txt", { type: "text/plain" })];
  change(input, "");
};

async function toReview(page, { keep = "", cookies = false } = {}) {
  fill(page, "keep_last", keep);
  if (cookies) chooseCookies(page);
  await submit(page);
  fill(page, "password", PASSWORD);
  fill(page, "password_repeat", PASSWORD);
  await submit(page);
  assert.equal(visibleStep(page), "review");
}

// --- The old view's fields and rules. ---

test("every field of the old setup view is here, with its words", () => {
  assert.deepEqual(
    FIELDS.map((f) => [f.name, f.step, f.label]),
    [
      ["keep_last", "defaults", "Global keep most recent episodes"],
      ["rumble_cookies", "defaults", "Rumble cookies.txt"],
      ["password", "secure", "New admin password"],
      ["password_repeat", "secure", "Repeat admin password"],
    ],
  );
  assert.equal(FIELDS[0].placeholder, "No global limit (default)");
  assert.match(FIELDS[1].help, /owner-only permissions.*never displayed/);
  assert.equal(FIELDS[2].help, "At least 12 characters.");
});

test("the step checks match the old form: optional whole retention, a 12-character password typed twice", () => {
  const values = (extra) => ({ keep_last: "", password: PASSWORD, password_repeat: PASSWORD, ...extra });
  assert.deepEqual(validateStep("defaults", values()), {});
  assert.deepEqual(validateStep("defaults", values({ keep_last: " 25 " })), {});
  for (const bad of ["0", "-3", "2.5", "lots"]) assert.ok(validateStep("defaults", values({ keep_last: bad })).keep_last, bad);
  assert.equal(validateStep("secure", values({ password: "" })).password, "Choose a new admin password.");
  assert.equal(validateStep("secure", values({ password: "elevenchars" })).password, "Use at least 12 characters.");
  assert.equal(validateStep("secure", values({ password_repeat: "something else" })).password_repeat, "The admin passwords do not match.");
});

test("the document changes only retention, the cookies file and the password hash, as the old view did", () => {
  const before = { cleanup: { keep_last: 9 }, providers: { rumble: { premium: true } }, tokens: { youtube: "__podsync_secret_unchanged__" }, feeds: { a: { url: "x" } } };
  const doc = setupDocument(before, { keepLast: "", cookiesPath: "/p/cookies.txt", passwordHash: HASH });
  assert.deepEqual(doc, {
    providers: { rumble: { premium: true, cookies_file: "/p/cookies.txt" } },
    tokens: { youtube: "__podsync_secret_unchanged__" },
    feeds: { a: { url: "x" } },
    admin: { password_hash: HASH },
  });
  assert.equal(before.cleanup.keep_last, 9, "the loaded document is not changed in place");
  assert.deepEqual(setupDocument({}, { keepLast: "40", passwordHash: HASH }), { cleanup: { keep_last: 40 }, admin: { password_hash: HASH } });
});

test("validation issues land on their field, and the rest is kept as text", () => {
  assert.deepEqual(
    placeIssues([
      { path: ["cleanup", "keep_last"], message: "must be positive" },
      { path: ["admin", "password_hash"], message: "bad hash" },
      { path: ["server", "port"], message: "in use" },
    ]),
    { fields: { keep_last: "must be positive", password: "bad hash" }, other: ["server.port: in use"] },
  );
});

// --- The page. ---

test("loads the configuration and opens on Defaults with every field", async () => {
  const { page, view, calls } = setup();
  assert.equal(view.title, "First-run setup");
  assert.ok(page.querySelector("ps-skeleton"), "loading first");
  await settle();
  assert.deepEqual(calls.map((c) => c.key), ["GET /api/config"]);
  assert.equal(visibleStep(page), "defaults");
  assert.equal(page.querySelector(".ps-add-feed-position").textContent, "Step 1 of 4 · Defaults");
  assert.equal(control(page, "keep_last").getAttribute("inputmode"), "numeric");
  assert.equal(control(page, "rumble_cookies").getAttribute("type"), "file");
  assert.equal(control(page, "password").getAttribute("type"), "password");
  assert.equal(control(page, "password").getAttribute("autocomplete"), "new-password");
  assert.ok(page.textContent.includes("No feed is required here"));
});

test("the cookies field is left out when the server takes no uploads", async () => {
  const { page } = setup({ me: { setup: true, files: false } });
  await settle();
  assert.equal(control(page, "rumble_cookies"), undefined);
});

test("a wrong field stops Continue, takes focus and is announced", async () => {
  const { page, said, pushed } = setup();
  await settle();
  fill(page, "keep_last", "0");
  await submit(page);
  assert.equal(visibleStep(page), "defaults");
  assert.match(errorOf(page, "keep_last"), /whole number/);
  assert.equal(document.activeElement, control(page, "keep_last"));
  assert.equal(said(), "1 field on this step needs attention.");
  fill(page, "keep_last", "12");
  assert.equal(errorOf(page, "keep_last"), "", "fixing it clears the error");
  await submit(page);
  assert.equal(visibleStep(page), "secure");
  assert.deepEqual(pushed, ["?step=secure"]);
  assert.equal(said(), "Step 2 of 4: Secure.");

  fill(page, "password", PASSWORD);
  fill(page, "password_repeat", "different words here");
  await submit(page);
  assert.equal(errorOf(page, "password_repeat"), "The admin passwords do not match.");
  assert.equal(document.activeElement, control(page, "password_repeat"));
});

test("Review never shows the password and says no feed is created", async () => {
  const { page, said } = setup();
  await settle();
  await toReview(page, { keep: "30", cookies: true });
  const text = page.querySelector(".ps-add-feed-summary").textContent;
  assert.ok(text.includes("Keep the 30 most recent episodes"));
  assert.ok(text.includes("cookies.txt, checked and stored privately"));
  assert.ok(text.includes("A new password is set. It takes effect after restart."));
  assert.ok(text.includes("None created"));
  assert.ok(!page.textContent.includes(PASSWORD), "the password is not in the page's text");
  assert.ok(!said().includes(PASSWORD));
  assert.equal(button(page, "Save global settings").getAttribute("type"), "submit");
});

test("saving sends the hash request, the cookies file and the configuration, then shows the old view's outcome", async () => {
  const { page, calls, view, shell } = setup();
  await settle();
  await toReview(page, { keep: "30", cookies: true });
  await submit(page);
  assert.deepEqual(calls.map((c) => c.key), ["GET /api/config", "POST /api/password-hash", "POST /api/rumble-cookies", "PUT /api/config"]);
  assert.deepEqual(calls[1].body, { password: PASSWORD });
  assert.ok(calls[2].body instanceof FormData);
  assert.equal(calls[2].body.get("file").name, "cookies.txt");
  const put = calls[3].body;
  assert.equal(put.version, CONFIG.version, "saved against the revision it was built from");
  assert.deepEqual(put.document, {
    ...DOCUMENT,
    admin: { ...DOCUMENT.admin, password_hash: HASH },
    cleanup: { keep_last: 30 },
    providers: { rumble: { cookies_file: "/srv/podsync/secrets/rumble-cookies.txt" } },
  });
  assert.equal(put.document.feeds, undefined, "no feed is created");

  assert.equal(visibleStep(page), "done");
  const done = page.querySelector("section[data-step='done']").textContent;
  assert.ok(done.includes("Global settings saved and live."));
  assert.ok(done.includes("No feed was created"));
  assert.ok(done.includes("The new admin password takes effect after restart."));
  assert.ok(done.includes("After the restart, sign in with it. The temporary password stops working"));
  assert.ok(!done.includes("keeps the temporary password"), "the sign-in page takes the new password too (P4-9)");
  assert.ok(done.includes("Rumble cookies stored: 3 rumble.com cookies, 1 already expired."));
  assert.equal(control(page, "password").value, "", "the password leaves the page");
  assert.ok(shell.notices.textContent.includes("Global settings saved."));
  assert.equal(page.querySelector("ps-steps").locked, true);
  assert.equal(view.draft(), null);
  assert.equal(view.canLeave(), true);
});

test("without a cookies file nothing is uploaded and providers are untouched", async () => {
  const { page, calls } = setup();
  await settle();
  await toReview(page);
  await submit(page);
  assert.ok(!calls.some((c) => c.key === "POST /api/rumble-cookies"));
  assert.equal(calls.at(-1).body.document.providers, undefined);
  assert.equal(calls.at(-1).body.document.cleanup, undefined, "an empty retention leaves no cleanup table");
});

test("the server's password refusal is shown under the password and nothing else is sent", async () => {
  const refusal = { status: 422, ok: false, method: "POST", body: { error: "the admin password must be at least 12 characters" } };
  const { page, calls, said } = setup({ answers: { "POST /api/password-hash": [refusal] } });
  await settle();
  await toReview(page, { cookies: true });
  await submit(page);
  assert.equal(visibleStep(page), "secure");
  assert.equal(errorOf(page, "password"), "the admin password must be at least 12 characters");
  assert.equal(document.activeElement, control(page, "password"));
  assert.ok(said().startsWith("Nothing was saved."));
  assert.ok(!calls.some((c) => c.key === "POST /api/rumble-cookies" || c.key === "PUT /api/config"));
});

test("a refused cookies file is shown under its field and the configuration is not saved", async () => {
  const refusal = { status: 422, ok: false, method: "POST", body: { error: "this is not a Netscape cookies file" } };
  const { page, calls } = setup({ answers: { "POST /api/rumble-cookies": [refusal] } });
  await settle();
  await toReview(page, { cookies: true });
  await submit(page);
  assert.equal(visibleStep(page), "defaults");
  assert.equal(errorOf(page, "rumble_cookies"), "this is not a Netscape cookies file");
  assert.ok(!calls.some((c) => c.key === "PUT /api/config"));
});

test("a 422 from the configuration puts each issue on its field and focuses the first", async () => {
  const invalid = { status: 422, ok: false, method: "PUT", body: { error: "invalid", validation: { errors: [{ path: ["cleanup", "keep_last"], message: "too large" }] } } };
  const { page, said } = setup({ answers: { "PUT /api/config": [invalid] } });
  await settle();
  await toReview(page, { keep: "99999" });
  await submit(page);
  assert.equal(visibleStep(page), "defaults");
  assert.equal(errorOf(page, "keep_last"), "too large");
  assert.equal(document.activeElement, control(page, "keep_last"));
  assert.deepEqual(page.querySelector("ps-steps").invalid, ["defaults"]);
  assert.equal(said(), "Nothing was saved. Podsync found 1 problem.");
});

test("a 409 blocks the save until the newer file is compared and my settings are applied to it", async () => {
  const newer = { ...CONFIG, version: "cccccccccccccccc3", document: { ...DOCUMENT, feeds: { talk: { url: "https://x" } } } };
  const conflict = { status: 409, ok: false, method: "PUT", body: { error: "the configuration changed", current: newer } };
  const { page, calls, said } = setup({
    answers: { "PUT /api/config": [conflict, ok({ version: "dddddddddddddddd4" }, "PUT")], "GET /api/config": [ok(CONFIG), ok(newer)] },
  });
  await settle();
  await toReview(page);
  await submit(page);
  assert.ok(page.querySelector(".ps-add-feed-conflict").textContent.length > 0, "the conflict is shown");
  await submit(page);
  assert.equal(said(), "A newer configuration exists. Compare it before saving again.");
  assert.equal(calls.filter((c) => c.key === "PUT /api/config").length, 1, "nothing is sent while in conflict");

  button(page.querySelector(".ps-add-feed-conflict"), "Compare revisions").click();
  await settle();
  const compared = page.querySelector(".ps-config-comparison").textContent;
  assert.ok(compared.includes("Your setup (not saved)"));
  assert.ok(compared.includes("Saved in the file now (cccccccccccc)"));
  assert.ok(compared.includes("Feeds: 1"));
  button(page, "Apply my settings to the newer version").click();
  await submit(page);
  const put = calls.filter((c) => c.key === "PUT /api/config").at(-1).body;
  assert.equal(put.version, "cccccccccccccccc3");
  assert.deepEqual(put.document.feeds, newer.document.feeds, "the newer file's feed is kept");
  assert.equal(visibleStep(page), "done");
});

test("a save without a connection keeps the retention as a draft, never the password, and offers Try again", async () => {
  const { page, view, calls } = setup({ answers: { "POST /api/password-hash": [{ status: 0, ok: false, method: "POST", body: null }, ok({ hash: HASH }, "POST")] } });
  await settle();
  await toReview(page, { keep: "15" });
  await submit(page);
  const result = page.querySelector(".ps-add-feed-save-result");
  assert.ok(result.textContent.includes("Podsync could not be reached."));
  assert.ok(result.textContent.includes("Nothing was saved, and your settings are still here."));
  assert.equal(control(page, "password").value, PASSWORD, "typed values stay in the page");
  const draft = view.draft();
  assert.deepEqual(draft, { eligible: true, sensitive: false, value: { step: "review", values: { keep_last: "15" } } });
  assert.ok(!JSON.stringify(draft).includes(PASSWORD));
  button(result, "Try again").click();
  await settle();
  assert.equal(calls.at(-1).key, "PUT /api/config");
  assert.equal(visibleStep(page), "done");
});

test("a draft brings back the step and the retention, and the passwords must be typed again", async () => {
  const { page, replaced } = setup({ draft: { step: "review", values: { keep_last: "7" } }, search: "?step=review" });
  await settle();
  assert.equal(control(page, "keep_last").value, "7");
  assert.equal(visibleStep(page), "secure", "Review needs the passwords first");
  assert.deepEqual(replaced, ["?step=secure"]);
});

test("leaving with unsaved input asks first", async () => {
  const { page, shell, view } = setup();
  await settle();
  assert.equal(view.canLeave(), true, "nothing typed yet");
  fill(page, "password", PASSWORD);
  const asked = view.canLeave();
  const dialog = shell.querySelector("ps-confirm");
  assert.ok(dialog.textContent.includes("Setup has not been saved."));
  button(dialog, "Discard changes").click();
  assert.equal(await asked, true);
  assert.equal(view.draft(), null);
});

test("Back and Forward move between steps and never skip a failing one", async () => {
  const { page, view, replaced } = setup();
  await settle();
  view.update("?step=review");
  assert.equal(visibleStep(page), "secure");
  assert.deepEqual(replaced, ["?step=secure"]);
  view.update("");
  assert.equal(visibleStep(page), "defaults");
});

test("after setup the page says it is complete and leads to the Library", async () => {
  const { page, calls, navigated } = setup({ me: { setup: false, files: true } });
  await settle();
  assert.deepEqual(calls, [], "nothing is loaded");
  assert.ok(page.textContent.includes("Setup is complete"));
  button(page, "Go to the Library").click();
  assert.deepEqual(navigated, ["/app/"]);
});

test("a listener is refused", async () => {
  const { page, calls } = setup({ role: LISTENER });
  await settle();
  assert.deepEqual(calls, []);
  assert.ok(page.textContent.includes("Only an administrator can run first-run setup."));
});

test("a failed load is a failure with Retry", async () => {
  const failed = { status: 500, ok: false, method: "GET", body: { error: { kind: "internal", message: "disk full" }, correlation_id: "abc123" } };
  const { page, calls } = setup({ answers: { "GET /api/config": [failed, ok(CONFIG)] } });
  await settle();
  assert.ok(page.textContent.includes("disk full"));
  assert.ok(page.textContent.includes("abc123"));
  button(page, "Try again").click();
  await settle();
  assert.equal(calls.length, 2);
  assert.equal(visibleStep(page), "defaults");
});
