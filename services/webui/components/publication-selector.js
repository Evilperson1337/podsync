import { Component, define, h } from "./base.js";

// ps-publication-selector picks a feed by its stable id, never by position.
export class PublicationSelector extends Component {
  static props = { feeds: [], selected: "", label: "Publication" };

  render() {
    const empty = this.feeds.length === 0;
    const select = h(
      "select",
      { "data-key": "select", disabled: empty, onchange: (event) => this.emit("ps-select", { id: event.target.value }) },
      empty
        ? h("option", { value: "" }, "No publications yet")
        : this.feeds.map((feed) => h("option", { value: feed.id, selected: feed.id === this.selected }, feed.title || feed.id)),
    );
    select.value = empty ? "" : this.selected;
    this.paint(h("label", { class: "ps-publication-selector" }, h("span", {}, this.label), select));
  }
}

define("ps-publication-selector", PublicationSelector);
