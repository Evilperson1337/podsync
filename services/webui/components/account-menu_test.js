import { events, mount, press, reset } from "./testing/dom.js";
import "./account-menu.js";
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);

const button = (el) => el.querySelector(".ps-account-button");
const panel = (el) => el.querySelector(".ps-account-panel");

test("shows the user and opens a panel with the role and Sign out", () => {
  const el = mount("ps-account-menu", { name: "josh", userRole: "Administrator" });
  assert.equal(button(el).textContent, "josh");
  assert.equal(button(el).getAttribute("aria-expanded"), "false");
  assert.equal(button(el).getAttribute("aria-controls"), panel(el).id);
  assert.equal(panel(el).hidden, true);

  button(el).click();
  assert.equal(button(el).getAttribute("aria-expanded"), "true");
  assert.equal(panel(el).hidden, false);
  assert.match(panel(el).textContent, /Signed in as Administrator/);
  assert.equal(document.activeElement.textContent, "Sign out");
});

test("Sign out tells the screen and closes the panel", () => {
  const el = mount("ps-account-menu", { name: "josh" });
  const signOuts = events(el, "ps-sign-out");
  button(el).click();
  panel(el).querySelector("button").click();
  assert.equal(signOuts.length, 1);
  assert.equal(panel(el).hidden, true);
});

test("Escape closes the panel and returns focus to the button", () => {
  const el = mount("ps-account-menu", { name: "josh" });
  button(el).click();
  press(document.activeElement, "Escape");
  assert.equal(panel(el).hidden, true);
  assert.equal(document.activeElement, button(el));
});

test("a click elsewhere on the page closes the panel", () => {
  const el = mount("ps-account-menu", { name: "josh" });
  const elsewhere = mount("button");
  button(el).click();
  elsewhere.click();
  assert.equal(panel(el).hidden, true);
  assert.equal(button(el).getAttribute("aria-expanded"), "false");
});
