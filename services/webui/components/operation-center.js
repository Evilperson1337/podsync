import { Component, define, h, visuallyHidden } from "./base.js";
import { statusInfo } from "./status-label.js";
import "./progress.js";

// ps-operation-center lists background operations with their state, progress and errors. Failed
// ones offer Retry. A polite live region announces each state change; polling lives elsewhere.
// "unconfirmed" means the browser has not read the outcome back, so it never reads as success.
export class OperationCenter extends Component {
  static props = { label: "Operations" };

  #operations = null;
  #list = null;
  #live = null;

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

  render() {
    if (!this.#list) {
      this.#list = h("div", { class: "ps-operation-list" });
      this.#live = h("div", { class: "ps-visually-hidden", "aria-live": "polite" });
      this.replaceChildren(h("section", { class: "ps-operation-center", "aria-label": this.label }, this.#list, this.#live));
    }
    const ops = this.operations;
    const list = ops.length ? h("ul", {}, ops.map((op) => this.row(op))) : h("p", { class: "ps-muted" }, "No background work right now.");
    const active = globalThis.document?.activeElement;
    const key = active && this.#list.contains(active) ? active.getAttribute("data-key") : null;
    this.#list.replaceChildren(list);
    if (key) this.#list.querySelector(`[data-key="${key}"]`)?.focus();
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
    return h(
      "li",
      { class: "ps-operation", "data-operation-id": op.id },
      h("span", { class: "ps-operation-label" }, op.label),
      status,
      progress,
      op.state === "failed" && op.error && h("p", { class: "ps-operation-error" }, op.error),
      op.state === "failed" &&
        h("button", { type: "button", "data-key": `retry-${op.id}`, onclick: () => this.emit("ps-retry", { id: op.id }) }, "Retry", visuallyHidden(` ${op.label}`)),
    );
  }
}

define("ps-operation-center", OperationCenter);
