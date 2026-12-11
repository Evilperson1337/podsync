// Run with: node --test services/admin/ui/login_test.js
const test = require("node:test");
const assert = require("node:assert");
const { messageFor } = require("./login.js");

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
