import { Component, define, h, uid, visuallyHidden } from "./base.js";

// ps-tabs follows the WAI-ARIA tabs pattern with automatic activation: one tab stop, arrow keys
// move and select (wrapping), Home and End jump. The screen fills panel(id); panels persist
// while the selection changes and are rebuilt only when tabs is replaced. A vertical set also
// takes the Up and Down arrows. A tab in invalid shows a mark and says it needs attention.
export class Tabs extends Component {
  static props = { tabs: [], selected: "", label: "", orientation: "horizontal", invalid: [] };

  #built = null;
  #parts = new Map();
  #prefix = uid("ps-tabs");

  panel(id) {
    this.#build();
    return this.#parts.get(id)?.panel ?? null;
  }

  render() {
    this.#build();
    const current = this.#current();
    const invalid = new Set(this.invalid);
    this.querySelector(".ps-tablist").setAttribute("aria-orientation", this.#vertical() ? "vertical" : "horizontal");
    for (const [id, { tab, panel, mark }] of this.#parts) {
      tab.setAttribute("aria-selected", String(id === current));
      tab.setAttribute("tabindex", id === current ? "0" : "-1");
      if (!invalid.has(id)) mark.remove();
      else if (!tab.contains(mark)) tab.append(mark);
      panel.hidden = id !== current;
    }
  }

  #vertical() {
    return this.orientation === "vertical";
  }

  #current() {
    return this.#parts.has(this.selected) ? this.selected : this.tabs[0]?.id;
  }

  #build() {
    if (this.#built === this.tabs) return;
    this.#built = this.tabs;
    this.#parts.clear();
    this.tabs.forEach((item, index) => {
      const tabId = `${this.#prefix}-tab-${index}`;
      const panelId = `${this.#prefix}-panel-${index}`;
      const mark = h("span", { class: "ps-tab-mark" }, h("span", { "aria-hidden": "true" }, "!"), visuallyHidden(", needs attention"));
      this.#parts.set(item.id, {
        mark,
        tab: h("button", { type: "button", role: "tab", id: tabId, "aria-controls": panelId, onclick: () => this.#choose(item.id) }, item.label),
        panel: h("div", { role: "tabpanel", class: "ps-tabpanel", id: panelId, "aria-labelledby": tabId, tabindex: "0" }),
      });
    });
    const parts = [...this.#parts.values()];
    this.replaceChildren(
      h(
        "div",
        { class: "ps-tablist", role: "tablist", "aria-label": this.label || null, onkeydown: (event) => this.#key(event) },
        parts.map((part) => part.tab),
      ),
      ...parts.map((part) => part.panel),
    );
  }

  #key(event) {
    const ids = [...this.#parts.keys()];
    const at = ids.indexOf(this.#current());
    const forward = (at + 1) % ids.length;
    const backward = (at - 1 + ids.length) % ids.length;
    const moves = { ArrowRight: forward, ArrowLeft: backward, Home: 0, End: ids.length - 1 };
    if (this.#vertical()) Object.assign(moves, { ArrowDown: forward, ArrowUp: backward });
    if (!Object.hasOwn(moves, event.key)) return;
    event.preventDefault();
    const id = ids[moves[event.key]];
    this.#choose(id);
    this.#parts.get(id).tab.focus();
  }

  #choose(id) {
    if (id === this.#current()) return;
    this.selected = id;
    this.emit("ps-tab-change", { id });
  }
}

define("ps-tabs", Tabs);
