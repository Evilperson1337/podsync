import { Component, define, h } from "./base.js";

// ps-empty-state explains why there is nothing here and offers the next step, if any.
export class EmptyState extends Component {
  static props = { heading: "", message: "", action: "" };

  render() {
    this.paint(
      h(
        "div",
        { class: "ps-empty-state" },
        h("h2", {}, this.heading),
        this.message && h("p", {}, this.message),
        this.action && h("button", { type: "button", "data-key": "action", onclick: () => this.emit("ps-action") }, this.action),
      ),
    );
  }
}

define("ps-empty-state", EmptyState);
