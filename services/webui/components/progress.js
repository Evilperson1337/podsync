import { Component, define, h } from "./base.js";

// ps-progress shows determinate progress when value is a number and indeterminate work
// otherwise. The visible text repeats what the progressbar role announces.
export class Progress extends Component {
  static props = { label: "", value: null, max: 100 };

  render() {
    const label = this.label || "Progress";
    const max = this.max > 0 ? this.max : 100;
    const determinate = typeof this.value === "number" && Number.isFinite(this.value);
    const value = determinate ? Math.min(Math.max(this.value, 0), max) : null;
    const percent = determinate ? Math.round((value / max) * 100) : null;

    const fill = h("span", { class: "ps-progress-fill" });
    if (determinate) fill.style.setProperty("width", `${percent}%`);
    const bar = h(
      "span",
      {
        class: determinate ? "ps-progress-bar" : "ps-progress-bar is-indeterminate",
        role: "progressbar",
        "aria-label": label,
        "aria-valuemin": 0,
        "aria-valuemax": max,
        "aria-valuenow": determinate ? value : null,
        "aria-valuetext": determinate ? `${percent}%` : "Working…",
      },
      fill,
    );
    this.paint(
      h("span", { class: "ps-progress-label" }, label),
      bar,
      h("span", { class: "ps-progress-text" }, determinate ? `${percent}%` : "Working…"),
    );
  }
}

define("ps-progress", Progress);
