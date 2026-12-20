import { Component, define, h, visuallyHidden } from "./base.js";

// ps-skeleton holds the place of content that is loading. Assistive technology hears only the
// label; the placeholder lines are hidden from it.
export class Skeleton extends Component {
  static props = { lines: 3, label: "Loading" };

  render() {
    this.setAttribute("aria-busy", "true");
    const count = Math.max(1, Math.floor(this.lines) || 1);
    const lines = Array.from({ length: count }, () => h("span", { class: "ps-skeleton-line" }));
    this.paint(visuallyHidden(this.label || "Loading"), h("span", { class: "ps-skeleton", "aria-hidden": "true" }, lines));
  }
}

define("ps-skeleton", Skeleton);
