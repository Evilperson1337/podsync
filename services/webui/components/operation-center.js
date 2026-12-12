import { Component, define, h, uid, visuallyHidden } from "./base.js";
import { statusInfo } from "./status-label.js";
import "./progress.js";

// The states whose work is still going on. Every other row is settled, or its outcome is unknown,
// and can be dismissed.
const ACTIVE = new Set(["queued", "running"]);

// How the one-line summary counts each state, in the order it lists them.
const SUMMARY = [
  ["running", "running"],
  ["queued", "queued"],
  ["unconfirmed", "not confirmed"],
  ["failed", "failed"],
  ["succeeded", "succeeded"],
  ["cancelled", "cancelled"],
];

/**
 * summarize is the one-line summary a narrow screen shows in place of the list, such as
 * "2 operations · 1 running · 1 failed".
 * @param {{state: string}[]} operations
 */
export function summarize(operations) {
  if (operations.length === 0) return "No operations";
  const parts = SUMMARY.map(([state, words]) => [operations.filter((op) => op.state === state).length, words])
    .filter(([count]) => count > 0)
    .map(([count, words]) => `${count} ${words}`);
  return [`${operations.length} operation${operations.length === 1 ? "" : "s"}`, ...parts].join(" · ");
}

// ps-operation-center lists background operations with their state, progress and errors. A failed
// row offers Retry only when it is retryable, and every row that is not queued or running offers
// Dismiss. A polite live region announces each state change; polling lives elsewhere.
// "unconfirmed" means the browser has not read the outcome back, so it never reads as success.
// On narrow screens (components.css) the list folds into a one-line summary that expands.
export class OperationCenter extends Component {
  static props = { label: "Operations" };

  #operations = null;
  #list = null;
  #live = null;
  #toggle = null;
  #section = null;
  #expanded = false;

  get operations() {
    return this.#operations ?? [];
  }

  // The first list is the starting point and is not announced; after that, every new operation
  // and every state change is.
  set operations(operations) {
    const before = this.#operations && new Map(this.#operations.map((op) => [op.id, op.state]));
    this.#operations = operations ?? [];
    this.update();
    if (!before || !this.#live) return;
    const changes = this.#operations
      .filter((op) => before.get(op.id) !== op.state)
      .map((op) => `${op.label}: ${statusInfo(op.state).text}.`);
    if (changes.length) this.#live.textContent = changes.join(" ");
  }

  get expanded() {
    return this.#expanded;
  }

  render() {
    if (!this.#list) {
      const listId = uid("ps-operations");
      this.#list = h("div", { class: "ps-operation-list", id: listId });
      this.#live = h("div", { class: "ps-visually-hidden", "aria-live": "polite" });
      this.#toggle = h("button", { type: "button", class: "ps-operation-toggle", "data-key": "toggle", "aria-controls": listId, onclick: () => this.#flip() });
      this.#section = h("section", { class: "ps-operation-center", "aria-label": this.label }, this.#toggle, this.#list, this.#live);
      this.replaceChildren(this.#section);
    }
    const ops = this.operations;
    this.#toggle.setAttribute("aria-expanded", String(this.#expanded));
    this.#toggle.textContent = summarize(ops);
    this.#section.classList.toggle("is-expanded", this.#expanded);
    const list = ops.length ? h("ul", {}, ops.map((op) => this.row(op))) : h("p", { class: "ps-muted" }, "No background work right now.");
    const active = globalThis.document?.activeElement;
    const key = active && this.#list.contains(active) ? active.getAttribute("data-key") : null;
    this.#list.replaceChildren(list);
    if (key) this.#list.querySelector(`[data-key="${key}"]`)?.focus();
  }

  #flip() {
    this.#expanded = !this.#expanded;
    this.render();
  }

  row(op) {
    const status = globalThis.document.createElement("ps-status-label");
    status.status = op.state;
    let progress = null;
    if (op.state === "running") {
      progress = globalThis.document.createElement("ps-progress");
      progress.label = op.label;
      progress.value = typeof op.progress === "number" ? op.progress : null;
    }
    const named = (words, key, event) =>
      h("button", { type: "button", "data-key": `${key}-${op.id}`, onclick: () => this.emit(event, { id: op.id }) }, words, visuallyHidden(` ${op.label}`));
    return h(
      "li",
      { class: "ps-operation", "data-operation-id": op.id },
      h("span", { class: "ps-operation-label" }, op.label),
      status,
      progress,
      op.error && h("p", { class: "ps-operation-error" }, op.error),
      op.state === "failed" && op.retryable === true && named("Retry", "retry", "ps-retry"),
      !ACTIVE.has(op.state) && named("Dismiss", "dismiss", "ps-dismiss"),
    );
  }
}

define("ps-operation-center", OperationCenter);
