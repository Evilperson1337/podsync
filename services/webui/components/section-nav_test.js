import { change, events, mount, reset } from "./testing/dom.js";
import "./section-nav.js";
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);

const items = [
  { id: "library", label: "Library", href: "/library", group: "Listen" },
  { id: "feeds", label: "Feeds", href: "/feeds", group: "Manage" },
  { id: "users", label: "Users", href: "/users", group: "Manage" },
];

test("is a labelled navigation landmark with the current section marked", () => {
  const el = mount("ps-section-nav", { items, current: "feeds", label: "Admin sections" });
  assert.equal(el.querySelector("nav").getAttribute("aria-label"), "Admin sections");
  assert.deepEqual(
    el.querySelectorAll("a").map((a) => [a.textContent, a.getAttribute("href")]),
    [["Library", "/library"], ["Feeds", "/feeds"], ["Users", "/users"]],
  );
  assert.equal(el.querySelector("[aria-current=page]").textContent, "Feeds");
  assert.deepEqual(el.querySelectorAll("h2").map((g) => g.textContent), ["Listen", "Manage"]);
});

test("a plain click is handed to the router instead of loading the page", () => {
  const el = mount("ps-section-nav", { items, current: "library" });
  const navigations = events(el, "ps-navigate");
  const link = el.querySelector('a[href="/users"]');
  const click = new MouseEvent("click", { bubbles: true, cancelable: true });
  link.dispatchEvent(click);
  assert.equal(click.defaultPrevented, true);
  assert.deepEqual(navigations, [{ id: "users", href: "/users" }]);
});

test("a modified click is left to the browser, so it can open a new tab", () => {
  const el = mount("ps-section-nav", { items });
  const navigations = events(el, "ps-navigate");
  const click = new MouseEvent("click", { bubbles: true, cancelable: true, ctrlKey: true });
  el.querySelector("a").dispatchEvent(click);
  assert.equal(click.defaultPrevented, false);
  assert.deepEqual(navigations, []);
});

test("the narrow-screen select is labelled, shows the current section and navigates", () => {
  const el = mount("ps-section-nav", { items, current: "library" });
  const select = el.querySelector("label select");
  assert.equal(select.closest("label").querySelector("span").textContent, "Sections");
  assert.equal(select.value, "library");
  const navigations = events(el, "ps-navigate");
  change(select, "feeds");
  assert.deepEqual(navigations, [{ id: "feeds", href: "/feeds" }]);
});

test("setting current moves the marker", () => {
  const el = mount("ps-section-nav", { items, current: "library" });
  el.current = "users";
  assert.equal(el.querySelector("[aria-current=page]").textContent, "Users");
  assert.equal(el.querySelectorAll("[aria-current]").length, 1);
});

test("on a page in no section the select shows the page title, not a blank", () => {
  const el = mount("ps-section-nav", { items, current: "", page: "Shared states" });
  const select = el.querySelector("label select");
  const first = select.querySelector("option");
  assert.equal(select.value, "");
  assert.equal(first.textContent, "Shared states");
  assert.ok(first.hasAttribute("disabled"), "it is not a choice");
  assert.equal(el.querySelector("[aria-current]"), null);

  el.page = "";
  assert.equal(el.querySelector("label select option").textContent, "—");
  el.current = "feeds";
  assert.equal(el.querySelectorAll("option").length, items.length, "a page in a section needs no stand-in");
});
