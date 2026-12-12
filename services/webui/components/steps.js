import { Component, define, h, visuallyHidden } from "./base.js";

// ps-steps shows where the user is in an ordered task (Add feed): every step in order, the current
// one marked with aria-current="step", the steps already done as buttons that go back to them, and
// those not reached yet as plain text. Tabs would let a user jump anywhere; a later step here opens
// only through the task's own Next, so it is not a button. A locked list (the task is finished)
// has no buttons at all.
export class Steps extends Component {
  static props = { steps: [], current: "", done: [], invalid: [], label: "", locked: false };

  render() {
    const done = new Set(this.done);
    const invalid = new Set(this.invalid);
    const items = this.steps.map((step, index) => {
      const current = step.id === this.current;
      const status = invalid.has(step.id) ? "needs attention" : current ? "current step" : done.has(step.id) ? "done" : "not reached yet";
      const mark = invalid.has(step.id) ? "!" : done.has(step.id) && !current ? "✓" : String(index + 1).padStart(2, "0");
      const body = [
        h("span", { class: "ps-step-mark", "aria-hidden": "true" }, mark),
        h("span", { class: "ps-step-text" }, h("span", { class: "ps-step-label" }, step.label), step.hint && h("span", { class: "ps-step-hint" }, step.hint)),
        visuallyHidden(`, ${status}`),
      ];
      const classes = ["ps-step", current && "is-current", done.has(step.id) && "is-done", invalid.has(step.id) && "is-invalid"].filter(Boolean).join(" ");
      const item = current
        ? h("span", { class: "ps-step-item", "aria-current": "step" }, body)
        : !this.locked && (done.has(step.id) || invalid.has(step.id))
          ? h("button", { type: "button", class: "ps-step-item", "data-key": step.id, onclick: () => this.emit("ps-step-select", { id: step.id }) }, body)
          : h("span", { class: "ps-step-item" }, body);
      return h("li", { class: classes }, item);
    });
    this.paint(h("nav", { class: "ps-steps", "aria-label": this.label || null }, h("ol", {}, items)));
  }
}

define("ps-steps", Steps);
