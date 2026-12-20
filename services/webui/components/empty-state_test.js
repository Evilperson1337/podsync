import { events, mount, reset } from "./testing/dom.js";
import "./empty-state.js";
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);

test("shows a heading, a message and an action that tells the screen", () => {
  const el = mount("ps-empty-state", { heading: "No feeds yet", message: "Add a channel to start.", action: "Add feed" });
  assert.equal(el.querySelector("h2").textContent, "No feeds yet");
  assert.equal(el.querySelector("p").textContent, "Add a channel to start.");
  const actions = events(el, "ps-action");
  el.querySelector("button").click();
  assert.equal(actions.length, 1);
});

test("without an action there is no button", () => {
  const el = mount("ps-empty-state", { heading: "No results" });
  assert.equal(el.querySelector("button"), null);
  assert.equal(el.querySelector("p"), null);
});
