import { mount, reset } from "./testing/dom.js";
import "./artwork-card.js";
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);

test("shows the artwork with alt text, the title and the subtitle", () => {
  const el = mount("ps-artwork-card", { src: "/artwork/news.jpg", heading: "Daily News", subtitle: "12 episodes" });
  const img = el.querySelector("img");
  assert.equal(img.getAttribute("src"), "/artwork/news.jpg");
  assert.equal(img.getAttribute("alt"), "Artwork for Daily News");
  assert.equal(el.querySelector(".ps-card-title").textContent, "Daily News");
  assert.equal(el.querySelector(".ps-card-subtitle").textContent, "12 episodes");
});

test("without artwork it shows a placeholder, not an image", () => {
  const el = mount("ps-artwork-card", { heading: "daily news" });
  assert.equal(el.querySelector("img"), null);
  assert.equal(el.querySelector(".ps-art-placeholder").textContent, "D");
});

test("artwork that fails to load is replaced by the placeholder", () => {
  const el = mount("ps-artwork-card", { src: "/artwork/missing.jpg", heading: "Talks" });
  el.querySelector("img").dispatchEvent(new Event("error"));
  assert.equal(el.querySelector("img"), null);
  assert.ok(el.querySelector(".ps-art-placeholder"));
});

test("explicit alt text wins", () => {
  const el = mount("ps-artwork-card", { src: "/a.jpg", alt: "A microphone", heading: "Talks" });
  assert.equal(el.querySelector("img").getAttribute("alt"), "A microphone");
});
