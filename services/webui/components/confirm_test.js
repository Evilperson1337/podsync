import { mount, press, reset } from "./testing/dom.js";
import "./confirm.js";
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);

const dialog = (el) => el.querySelector("dialog");
const button = (el, text) => el.querySelectorAll("button").find((b) => b.textContent === text);

test("opens a modal dialog labelled by its title and message", () => {
  const el = mount("ps-confirm");
  el.open({ title: "Delete feed?", message: "Episodes stay on disk.", confirmLabel: "Delete" });
  const d = dialog(el);
  assert.equal(d.open, true);
  assert.equal(el.querySelector(`#${d.getAttribute("aria-labelledby")}`).textContent, "Delete feed?");
  assert.equal(el.querySelector(`#${d.getAttribute("aria-describedby")}`).textContent, "Episodes stay on disk.");
  assert.ok(button(el, "Delete"));
});

test("confirming resolves true and returns focus to the opener", async () => {
  const opener = mount("button");
  const el = mount("ps-confirm");
  opener.focus();
  const answer = el.open({ title: "Refresh now?" });
  assert.equal(document.activeElement, button(el, "Confirm"));
  button(el, "Confirm").click();
  assert.equal(await answer, true);
  assert.equal(dialog(el).open, false);
  assert.equal(document.activeElement, opener);
});

test("Cancel and Escape resolve false", async () => {
  const el = mount("ps-confirm");
  const cancelled = el.open({ title: "Refresh now?" });
  button(el, "Cancel").click();
  assert.equal(await cancelled, false);

  const escaped = el.open({ title: "Refresh now?" });
  press(document.activeElement, "Escape");
  assert.equal(await escaped, false);
  assert.equal(dialog(el).open, false);
});

test("a destructive question starts on Cancel and marks the confirm button", () => {
  const el = mount("ps-confirm");
  el.open({ title: "Delete feed?", confirmLabel: "Delete", destructive: true });
  assert.equal(document.activeElement, button(el, "Cancel"));
  assert.ok(button(el, "Delete").classList.contains("is-destructive"));
});

test("opening again settles the earlier question as false", async () => {
  const el = mount("ps-confirm");
  const first = el.open({ title: "One?" });
  const second = el.open({ title: "Two?" });
  assert.equal(await first, false);
  button(el, "Confirm").click();
  assert.equal(await second, true);
});

test("close withdraws an open question as Cancel would", async () => {
  const el = mount("ps-confirm");
  el.close();
  const answer = el.open({ title: "Remove stored media?", destructive: true });
  el.close();
  assert.equal(await answer, false);
  assert.equal(dialog(el).open, false);
});
