import { Component, define, h, uid } from "./base.js";

// ps-tabs follows the WAI-ARIA tabs pattern with automatic activation: one tab stop, arrow keys
// move and select (wrapping), Home and End jump. The screen fills panel(id); panels persist
// while the selection changes and are rebuilt only when tabs is replaced.
export class Tabs extends Component {
  static props = { tabs: [], selected: "", label: "" };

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
    for (const [id, { tab, panel }] of this.#parts) {
      tab.setAttribute("aria-selected", String(id === current));
      tab.setAttribute("tabindex", id === current ? "0" : "-1");
      panel.hidden = id !== current;
    }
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
      this.#parts.set(item.id, {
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
    const moves = { ArrowRight: (at + 1) % ids.length, ArrowLeft: (at - 1 + ids.length) % ids.length, Home: 0, End: ids.length - 1 };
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
