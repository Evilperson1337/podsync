import { Component, define, h } from "./base.js";

// ps-filter-chips is a group of toggle buttons. Pressed state is aria-pressed and a visible
// check mark, not colour alone. selected accepts any iterable of option ids.
export class FilterChips extends Component {
  static props = { options: [], selected: [], label: "Filters" };

  render() {
    const selected = new Set(this.selected);
    this.paint(
      h(
        "div",
        { class: "ps-filter-chips", role: "group", "aria-label": this.label },
        this.options.map((option) =>
          h(
            "button",
            {
              type: "button",
              class: "ps-chip",
              "data-key": option.id,
              "aria-pressed": String(selected.has(option.id)),
              onclick: () => this.toggle(option.id),
            },
            h("span", { class: "ps-chip-check", "aria-hidden": "true" }, selected.has(option.id) ? "✓ " : ""),
            option.label,
          ),
        ),
      ),
    );
  }

  toggle(id) {
    const selected = new Set(this.selected);
    if (selected.has(id)) selected.delete(id);
    else selected.add(id);
    this.selected = this.options.map((option) => option.id).filter((optionId) => selected.has(optionId));
    this.emit("ps-filter-change", { selected: [...this.selected] });
  }
}

define("ps-filter-chips", FilterChips);
