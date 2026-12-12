import { change, events, reset } from "./testing/dom.js";
import { h } from "./base.js";
import "./revision-form.js";
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);

function setup(revision = "r1") {
  const el = document.createElement("ps-revision-form");
  el.append(
    h(
      "form",
      {},
      h("input", { name: "title", value: "Daily News" }),
      h("input", { name: "explicit", type: "checkbox" }),
      h("button", { type: "submit" }, "Save"),
    ),
  );
  document.body.append(el);
  el.baseRevision = revision;
  return el;
}

const message = (el) => el.querySelector(".ps-conflict");
const submit = (el) => el.querySelector('button[type="submit"]').click();

test("saving sends the base revision and the form's values", () => {
  const el = setup("r7");
  const saves = events(el, "ps-save");
  change(el.querySelector('[name="title"]'), "Morning News");
  change(el.querySelector('[name="explicit"]'), true);
  assert.equal(el.dirty, true);
  submit(el);
  assert.deepEqual(saves, [{ revision: "r7", values: { title: "Morning News", explicit: true } }]);
});

test("a newer server revision while editing is a conflict that blocks saving", () => {
  const el = setup("r1");
  const conflicts = events(el, "ps-conflict");
  const saves = events(el, "ps-save");
  change(el.querySelector('[name="title"]'), "Mine");
  el.serverRevision = "r2";
  assert.equal(el.conflict, true);
  assert.equal(message(el).hidden, false);
  assert.equal(message(el).getAttribute("role"), "alert");
  assert.match(message(el).textContent, /newer version \(revision r2\)/);
  assert.deepEqual(conflicts, [{ baseRevision: "r1", serverRevision: "r2" }]);

  submit(el);
  assert.deepEqual(saves, []);
  assert.equal(document.activeElement, message(el));
  assert.equal(el.querySelector('[name="title"]').value, "Mine");
});

test("a newer server revision without edits is not a conflict", () => {
  const el = setup("r1");
  el.serverRevision = "r2";
  assert.equal(el.conflict, false);
  assert.equal(message(el).hidden, true);
});

test("the conflict offers to load the latest version, and a new base revision clears it", () => {
  const el = setup("r1");
  change(el.querySelector('[name="title"]'), "Mine");
  el.serverRevision = "r2";
  const reloads = events(el, "ps-reload");
  message(el).querySelector("button").click();
  assert.deepEqual(reloads, [{ revision: "r2" }]);

  el.baseRevision = "r2";
  assert.equal(el.conflict, false);
  assert.equal(el.dirty, false);
  assert.equal(message(el).hidden, true);
});
