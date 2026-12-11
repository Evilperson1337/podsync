import { mount, reset } from "./testing/dom.js";
import "./app-shell.js";
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);

test("lays out banner, main and player landmarks and exposes each region", () => {
  const el = mount("ps-app-shell");
  assert.equal(el.querySelector("header").contains(el.topBar), true);
  assert.equal(el.stage, el.querySelector("main"));
  assert.equal(el.player.getAttribute("aria-label"), "Player");
  for (const region of [el.topBar, el.contextBar, el.notices, el.sidebar, el.stage, el.player, el.announcer]) assert.equal(el.contains(region), true);
  assert.equal(el.querySelector(".ps-brand").textContent, "Podsync");
});

test("the skip link moves focus to the main content", () => {
  const el = mount("ps-app-shell");
  const skip = el.querySelector("a");
  assert.equal(skip.textContent, "Skip to content");
  skip.click();
  assert.equal(document.activeElement, el.stage);
});

test("region contents survive a re-render", () => {
  const el = mount("ps-app-shell");
  const audio = document.createElement("audio");
  el.player.append(audio);
  el.stage.append("Library");
  el.brand = "Podsync Admin";
  assert.equal(el.player.contains(audio), true);
  assert.equal(el.stage.textContent, "Library");
  assert.equal(el.querySelector(".ps-brand").textContent, "Podsync Admin");
});

test("regions can be filled before the shell is attached", () => {
  const el = document.createElement("ps-app-shell");
  el.stage.append("early");
  document.body.append(el);
  assert.equal(el.querySelector("main").textContent, "early");
  assert.equal(el.querySelectorAll("main").length, 1);
});

test("the announcer is one empty polite live region from the start", () => {
  const el = mount("ps-app-shell");
  assert.equal(el.announcer.getAttribute("aria-live"), "polite");
  assert.equal(el.announcer.getAttribute("role"), "status");
  assert.equal(el.announcer.textContent, "");
  assert.equal(el.querySelectorAll("[aria-live]").length, 1);
  assert.equal(el.stage.contains(el.announcer), false, "redrawing the stage never replaces it");
});
