import { events, mount, reset } from "./testing/dom.js";
import "./inspector.js";
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);

test("is a complementary region named by its heading, with a body for the screen", () => {
  const el = mount("ps-inspector", { heading: "Episode details" });
  const aside = el.querySelector("aside");
  assert.equal(el.querySelector(`#${aside.getAttribute("aria-labelledby")}`).textContent, "Episode details");
  el.body.append("Duration 12:00");
  el.heading = "Feed details";
  assert.equal(el.querySelector("h2").textContent, "Feed details");
  assert.equal(el.body.textContent, "Duration 12:00");
});

test("show moves focus in; Close hides it, returns focus to the opener and tells the screen", () => {
  const opener = mount("button");
  const el = mount("ps-inspector", { heading: "Details" });
  el.hidden = true;
  opener.focus();
  el.show();
  assert.equal(el.hidden, false);
  assert.equal(document.activeElement, el.querySelector("h2"));

  const closes = events(el, "ps-close");
  el.querySelector("button").click();
  assert.equal(el.hidden, true);
  assert.equal(document.activeElement, opener);
  assert.equal(closes.length, 1);
});
