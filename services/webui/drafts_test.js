import { createDrafts, holdsSecret } from "./drafts.js";
import { test } from "node:test";
import assert from "node:assert/strict";

const offer = (value) => ({ eligible: true, sensitive: false, value });

function signedIn(user = "ana") {
  const drafts = createDrafts();
  drafts.signIn(user);
  return drafts;
}

test("an eligible, non-sensitive draft is kept per path", () => {
  const drafts = signedIn();
  assert.equal(drafts.keep("/app/feeds/a/settings", offer({ title: "Science Weekly — edited" })), true);
  assert.deepEqual(drafts.get("/app/feeds/a/settings"), { title: "Science Weekly — edited" });
  assert.equal(drafts.get("/app/feeds/b/settings"), null);
  assert.equal(drafts.held(), true);
});

test("a draft that is not declared eligible and non-sensitive is dropped", () => {
  const drafts = signedIn();
  const refused = [
    null,
    undefined,
    "bare value",
    { title: "x" },
    { eligible: true, value: { title: "x" } },
    { sensitive: false, value: { title: "x" } },
    { eligible: true, sensitive: true, value: { title: "x" } },
    { eligible: "yes", sensitive: false, value: { title: "x" } },
    { eligible: true, sensitive: false },
  ];
  for (const offered of refused) {
    drafts.keep("/app/feeds/new", offer({ url: "https://example.com/feed" }));
    assert.equal(drafts.keep("/app/feeds/new", offered), false, JSON.stringify(offered));
    assert.equal(drafts.get("/app/feeds/new"), null, "a refused offer also forgets the earlier draft");
  }
  assert.equal(drafts.held(), false);
});

test("a value with a secret-looking key is refused even when declared non-sensitive", () => {
  const drafts = signedIn();
  const secrets = [
    { password: "hunter2" },
    { apiKey: "k" },
    { api_key: "k" },
    { "X-Auth-Token": "t" },
    { Cookies: "c" },
    { clientSecret: "s" },
    { feed: { auth: { credentials: { user: "u" } } } },
    { hooks: [{ url: "https://x", privateKey: "p" }] },
  ];
  for (const value of secrets) {
    assert.equal(drafts.keep("/app/feeds/new", offer(value)), false, JSON.stringify(value));
    assert.equal(drafts.get("/app/feeds/new"), null);
  }
});

test("keys that only contain a secret word's letters are not secrets", () => {
  for (const value of [{ keyword: "x" }, { keepLast: 20 }, { monkey: 1 }, { tokenizer: "x" }, { title: "password reset episode" }]) {
    assert.equal(holdsSecret(value), false, JSON.stringify(value));
  }
});

test("a kept draft is a copy the view cannot change afterwards", () => {
  const drafts = signedIn();
  const value = { rules: [{ field: "title" }] };
  drafts.keep("/p", offer(value));
  value.rules[0].field = "changed";
  const first = drafts.get("/p");
  first.rules.push({ field: "added" });
  assert.deepEqual(drafts.get("/p"), { rules: [{ field: "title" }] });
});

test("after expiry drafts are kept but not shown until the same account signs in", () => {
  const drafts = signedIn("ana");
  drafts.keep("/app/feeds/a/settings", offer({ title: "edited" }));
  drafts.expire();
  assert.equal(drafts.get("/app/feeds/a/settings"), null, "nothing is shown while signed out");
  assert.equal(drafts.held(), true, "the shell can tell a draft is held without seeing it");
  drafts.signIn("ana");
  assert.deepEqual(drafts.get("/app/feeds/a/settings"), { title: "edited" });
});

test("a different account discards every draft", () => {
  const drafts = signedIn("ana");
  drafts.keep("/app/feeds/a/settings", offer({ title: "edited" }));
  drafts.expire();
  drafts.signIn("bo");
  assert.equal(drafts.get("/app/feeds/a/settings"), null);
  assert.equal(drafts.held(), false);
  drafts.signIn("ana");
  assert.equal(drafts.get("/app/feeds/a/settings"), null, "the draft is gone, not set aside");
});
