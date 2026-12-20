import { Component, define, h } from "./base.js";

// ps-section-nav lists the sections the signed-in role may use. Links stay real links, so a
// modified click opens a new tab; a plain click is handed to the router as ps-navigate. Narrow
// screens get a labelled select instead (components.css shows one or the other). On a page that is
// in no section the select shows the page's title, so it is never blank.
export class SectionNav extends Component {
  static props = { items: [], current: "", label: "Sections", page: "" };

  render() {
    const groups = new Map();
    for (const item of this.items) {
      const group = item.group ?? "";
      if (!groups.has(group)) groups.set(group, []);
      groups.get(group).push(item);
    }
    const lists = [...groups].map(([group, items]) => [
      group && h("h2", { class: "ps-nav-group" }, group),
      h(
        "ul",
        { class: "ps-nav-list" },
        items.map((item) =>
          h(
            "li",
            {},
            h(
              "a",
              {
                href: item.href,
                "data-key": `link-${item.id}`,
                "aria-current": item.id === this.current ? "page" : null,
                onclick: (event) => this.follow(event, item),
              },
              item.label,
            ),
          ),
        ),
      ),
    ]);
    const select = h(
      "select",
      { "data-key": "select", onchange: (event) => this.go(this.items.find((item) => item.id === event.target.value)) },
      !this.items.some((item) => item.id === this.current) && h("option", { value: "", selected: true, disabled: true }, this.page || "—"),
      this.items.map((item) => h("option", { value: item.id, selected: item.id === this.current }, item.label)),
    );
    select.value = this.current;
    this.paint(
      h(
        "nav",
        { class: "ps-section-nav", "aria-label": this.label },
        h("div", { class: "ps-nav-links" }, lists),
        h("label", { class: "ps-nav-mobile" }, h("span", {}, this.label), select),
      ),
    );
  }

  follow(event, item) {
    if (event.button !== 0 || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
    event.preventDefault();
    this.go(item);
  }

  go(item) {
    if (item) this.emit("ps-navigate", { id: item.id, href: item.href });
  }
}

define("ps-section-nav", SectionNav);
