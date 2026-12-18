import { mount, reset } from "./components/testing/dom.js";
import "./components/app-shell.js";
import { createStateView } from "./state-view.js";
import { mountLedger, selectLedgerEpisodes } from "./ledger.js";
import { beforeEach, test } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);
const settle = () => new Promise((resolve) => setTimeout(resolve, 0));
const button = (root, label) => root.querySelectorAll("button").find((node) => node.textContent === label);
const episode = { id: "ep 1", title: "First episode", status: "published", downloaded: true, protected: false, unpublished: false, revision: 0 };
const deferred = { ...episode, id: "deferred", title: "Later", status: "new", downloaded: false, reason_code: "page_size_limit" };

function setup({ items = [episode, deferred], outcome = { ok: true, status: 200, body: {} }, search = "" } = {}) {
  const calls = [];
  const paths = [];
  const api = { request: async (path, options = {}) => {
    calls.push({ path, ...options });
    if (options.method) return outcome;
    return { ok: true, status: 200, body: { episodes: items } };
  } };
  const shell = mount("ps-app-shell");
  const states = createStateView({ shell, location: { pathname: "/app/ledger/show", search } });
  const view = mountLedger({ api, states, feeds: { load: async () => ({ ok: true, body: { feeds: [{ id: "show", title: "Show" }] } }) }, params: { feedId: "show" }, search, replace: (path) => paths.push(path) });
  shell.stage.append(view.page);
  return { page: view.page, calls, paths };
}

test("ledger includes lifecycle and deferred reason, with per-episode actions", async () => {
  const { page } = setup();
  await settle();
  assert.equal(page.querySelectorAll(".ps-ledger-row").length, 2);
  assert.match(page.textContent, /page_size_limit/);
  assert.equal(page.querySelector("ps-status-label").status, "published");
  assert.ok(button(page.querySelectorAll(".ps-ledger-row")[0], "Unpublish"));
  assert.equal(button(page.querySelectorAll(".ps-ledger-row")[1], "Unpublish"), undefined);
});

test("an action writes only after confirmation and sends the observed revision", async () => {
  const { page, calls } = setup();
  await settle();
  button(page, "Unpublish").click();
  assert.equal(calls.filter((call) => call.method).length, 0);
  assert.match(page.querySelector(".ps-ledger-confirm").textContent, /retained for undo/);
  button(page, "Confirm unpublish").click();
  await settle();
  assert.deepEqual(calls.find((call) => call.method), {
    path: "/api/v1/feeds/show/ledger/ep%201", method: "PUT", body: { action: "unpublish", revision: 0, confirmed: true },
  });
});

test("cancel writes nothing and undo offers the inverse action", async () => {
  const { page, calls } = setup({ items: [{ ...episode, unpublished: true, protected: true, revision: 3 }] });
  await settle();
  assert.ok(button(page, "Undo unpublish"));
  button(page, "Unprotect").click();
  assert.match(page.querySelector(".ps-ledger-confirm").textContent, /future cleanup run/);
  button(page, "Cancel").click();
  assert.equal(page.querySelector(".ps-ledger-confirm").children.length, 0);
  assert.equal(calls.filter((call) => call.method).length, 0);
});

test("a stale action reloads the inventory and asks for a fresh confirmation", async () => {
  const { page, calls } = setup({ outcome: { ok: false, status: 409, body: { error: { kind: "conflict", message: "changed" } } } });
  await settle();
  button(page, "Protect").click();
  button(page, "Confirm protect").click();
  await settle();
  assert.equal(calls.filter((call) => !call.method).length, 2);
  assert.match(page.textContent, /Review the current ledger/);
});

test("the chooser clears the loading skeleton once the feeds are listed", async () => {
  const shell = mount("ps-app-shell");
  const states = createStateView({ shell, location: { pathname: "/app/ledger", search: "" } });
  const view = mountLedger({ api: { request: async () => ({ ok: true, status: 200, body: {} }) }, states, feeds: { load: async () => ({ ok: true, body: { feeds: [{ id: "show", title: "Show" }] } }) }, params: {}, search: "", replace: () => {} });
  shell.stage.append(view.page);
  assert.ok(view.page.querySelector("ps-skeleton"), "loading state is shown before the feeds load");
  await settle();
  assert.ok(view.page.querySelector(".ps-ledger-chooser a"));
  assert.equal(view.page.querySelector("ps-skeleton"), null);
  assert.equal(view.page.querySelector(".ps-ledger-loading"), null);
});

test("filters search titles, ids and reason codes", () => {
  assert.deepEqual(selectLedgerEpisodes([episode, deferred], { q: "page_size" }), [deferred]);
  assert.deepEqual(selectLedgerEpisodes([episode, deferred], { status: "published" }), [episode]);
  assert.deepEqual(selectLedgerEpisodes([{ ...episode, protected: true }, deferred], { policy: "protected" }).map((item) => item.id), [episode.id]);
});

test("publication failure keeps the saved choice and retries with its new revision", async () => {
  const { page, calls } = setup({ outcome: { ok: true, status: 200, body: { revision: 1, unpublished: true, published: false, warning: "The choice was saved, but publication failed." } } });
  await settle();
  button(page, "Unpublish").click();
  button(page, "Confirm unpublish").click();
  await settle();
  assert.match(page.textContent, /choice was saved/);
  button(page, "Retry publication").click();
  button(page, "Confirm unpublish").click();
  await settle();
  assert.equal(calls.filter((call) => call.method).at(-1).body.revision, 1);
});

test("search replaces only the query so a reload keeps the filter", async () => {
  const { page, paths } = setup();
  await settle();
  const search = page.querySelector('input[type="search"]');
  search.value = "page_size_limit";
  search.dispatchEvent(new Event("input"));
  assert.deepEqual(paths, ["?q=page_size_limit"]);
  assert.equal(page.querySelectorAll(".ps-ledger-row").length, 1);
});

test("the inventory is rendered in pages", async () => {
  const { page } = setup({ items: Array.from({ length: 55 }, (_, i) => ({ ...episode, id: `ep${i}` })) });
  await settle();
  assert.equal(page.querySelectorAll(".ps-ledger-row").length, 50);
  button(page, "Show more").click();
  assert.equal(page.querySelectorAll(".ps-ledger-row").length, 55);
});
