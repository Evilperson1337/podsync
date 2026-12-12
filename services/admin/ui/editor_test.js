"use strict";

// Lightweight DOM harness for regression-testing editor search against nested schema controls.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const vm = require("node:vm");

class Node {
  constructor(tag, attrs = {}) {
    this.tagName = tag.toUpperCase();
    this.attrs = { ...attrs };
    this.dataset = {};
  if (attrs["data-path"]) this.dataset.path = attrs["data-path"];
    this.children = [];
    this.parentElement = null;
    this.hidden = false;
    this.open = false;
    this.value = attrs.value || "";
    this._textContent = attrs.text || "";
    this.listeners = {};
    this.classList = { add() {}, remove() {}, contains() { return false; } };
  }
  append(...children) { for (const child of children.flat()) if (child instanceof Node) { child.parentElement = this; this.children.push(child); } }
  replaceChildren(...children) { this.children = []; this.append(...children); }
  addEventListener(name, fn) { this.listeners[name] = fn; }
  setAttribute(name, value) { this.attrs[name] = value; }
  set hidden(value) { this._hidden = value; }
  get hidden() { return this._hidden || false; }
  set textContent(value) { this._textContent = value; }
  get textContent() { return this._textContent + this.children.map((child) => child.textContent).join(""); }
  getAttribute(name) { return this.attrs[name] || null; }
  querySelectorAll(selector) { return descendants(this).filter((node) => matches(node, selector)); }
  querySelector(selector) { return this.querySelectorAll(selector)[0] || null; }
  closest(selector) { for (let node = this; node; node = node.parentElement) if (matches(node, selector)) return node; return null; }
  matches(selector) { return matches(this, selector); }
  scrollIntoView() {}
  focus() {}
}

function descendants(root) { return root.children.flatMap((child) => [child, ...descendants(child)]); }
function matches(node, selector) {
  if (selector.includes(",")) return selector.split(",").some((part) => matches(node, part.trim()));
  if (selector === "details[data-path]") return node.tagName === "DETAILS" && Boolean(node.dataset.path);
  if (selector === ".field[data-path]") return node.attrs.class === "field" && Boolean(node.dataset.path);
  if (selector === ".field:not([hidden])") return node.attrs.class === "field" && !node.hidden;
  if (selector === ".map" || selector === ".object-list") return node.attrs.class === selector.slice(1);
  if (selector === "input, select, textarea") return ["INPUT", "SELECT", "TEXTAREA"].includes(node.tagName);
  return false;
}

const elements = new Map();
const document = {
  createElement: (tag) => new Node(tag),
  getElementById: (id) => elements.get(id) || null,
  querySelectorAll: (selector) => elements.get("editor-form").querySelectorAll(selector.replace("#editor-form ", "")),
  querySelector: (selector) => {
    if (selector === "[data-config-category].active") return null;
    return null;
  },
  addEventListener(name, fn) { if (name === "DOMContentLoaded") fn(); },
};
for (const id of ["editor-form", "editor-search-input", "editor-search-count", "editor-state", "editor-save", "editor-discard", "editor-validate", "editor-file", "editor-messages", "editor-restart", "editor-preview-wrap", "editor-preview"]) elements.set(id, new Node("div"));
elements.get("editor-form").id = "editor-form";
elements.get("editor-search-input").value = "";

function el(tag, attrs = {}, children = []) {
  const node = new Node(tag, attrs);
  node.textContent = attrs.text || "";
  node.append(...children);
  return node;
}
const window = { addEventListener() {} };
const context = { document, window, el, api: async (path) => {
  if (path === "api/schema") return { type: "object", "x-order": ["feeds"], properties: { feeds: { type: "object", additionalProperties: { type: "object", "x-order": ["url", "filters"], properties: {
    url: { type: "string", description: "Source URL" },
    filters: { type: "object", "x-order": ["max_duration"], properties: { max_duration: { type: "integer", description: "Maximum episode duration" } } },
  } } } } };
  if (path === "api/config") return { document: { feeds: { news: { url: "https://example.test", filters: { max_duration: 120 } } } }, pending_restart: [], path: "config.toml", format: "toml" };
  throw new Error("unexpected API: " + path);
}, apiSend: async () => ({ ok: true }), confirm: () => true, alert() {}, console, Set, Math, JSON, Number, Array, Object, String, Boolean, FormData: class {}, fetch: async () => ({ ok: true, json: async () => ({}) }) };
vm.runInNewContext(fs.readFileSync(__dirname + "/editor.js", "utf8"), context);

async function run() {
  await context.window.PodsyncEditor.show();
  const fields = document.querySelectorAll("#editor-form .field[data-path]");
  assert.equal(fields.length, 2);
  const input = elements.get("editor-search-input");
  input.value = "max_duration";
  input.listeners.input();
  const matching = fields.find((field) => field.dataset.path.endsWith("max_duration"));
  const other = fields.find((field) => field.dataset.path.endsWith("url"));
  assert.equal(matching.hidden, false);
  assert.equal(other.hidden, true);
  assert.equal(elements.get("editor-search-count").textContent, "1 matching option");
  input.value = "no such option";
  input.listeners.input();
  assert.equal(elements.get("editor-search-count").textContent, "No matching options");
  console.log("editor search tests passed");
}
run().catch((err) => { console.error(err); process.exitCode = 1; });
