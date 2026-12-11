// Run with: node --test services/admin/ui/users_test.js
const test = require("node:test");
const assert = require("node:assert");
const { actionsFor, errorText } = require("./users.js");

test("the recovery administrator can only have its password reset", () => {
  assert.deepStrictEqual(actionsFor({ recovery: true, disabled: false }), ["password"]);
});

test("active accounts can be disabled, disabled ones enabled", () => {
  assert.deepStrictEqual(actionsFor({ recovery: false, disabled: false }), ["disable", "password"]);
  assert.deepStrictEqual(actionsFor({ recovery: false, disabled: true }), ["enable", "password"]);
});

test("field errors are listed, otherwise the message is used", () => {
  assert.strictEqual(
    errorText({ status: 422, data: { error: { message: "the account is not valid", fields: { password: "too short" } } } }),
    "password: too short",
  );
  assert.strictEqual(errorText({ status: 409, data: { error: { message: "a user with that name already exists" } } }), "a user with that name already exists");
  assert.strictEqual(errorText({ status: 500, data: null }), "Request failed (500).");
});
