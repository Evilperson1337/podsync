// Run with: node --test services/admin/ui/login_test.js
const test = require("node:test");
const assert = require("node:assert");
const { messageFor, safeNext } = require("./login.js");

test("sign-in failures read as plain sentences", () => {
  assert.strictEqual(messageFor(401, null), "Wrong username or password.");
  assert.strictEqual(messageFor(429, null), "Too many sign-in attempts. Wait 15 minutes, then try again.");
  assert.strictEqual(messageFor(422, null), "Enter a username and a password.");
  assert.strictEqual(
    messageFor(403, { error: { message: "this account cannot use the admin interface" } }),
    "this account cannot use the admin interface",
  );
  assert.strictEqual(messageFor(403, null), "This account cannot use the admin interface.");
  assert.strictEqual(messageFor(500, { error: { message: "internal error" } }), "internal error");
  assert.strictEqual(messageFor(502, null), "Sign-in failed. Try again.");
});

test("after sign-in the browser returns only to a path on this server", () => {
  assert.strictEqual(safeNext("/app/feeds/abc"), "/app/feeds/abc");
  assert.strictEqual(safeNext("/app/feeds/a%2Fb/episodes/e%201?tab=notes"), "/app/feeds/a%2Fb/episodes/e%201?tab=notes");
  assert.strictEqual(safeNext("/"), "/");
  for (const unsafe of [
    null,
    "",
    "app/feeds/abc",
    "//evil.example/app/",
    "/\\evil.example/app/",
    "\\\\evil.example",
    "https://evil.example/",
    "javascript:alert(1)",
    "/\t/evil.example",
    "/\n/evil.example",
    " /app/",
  ]) {
    assert.strictEqual(safeNext(unsafe), "./", JSON.stringify(unsafe));
  }
});
