import { Component, define, h, uid } from "./base.js";

// ps-inspector is a named complementary panel for details beside the main content. The screen
// fills `body`; show(opener) moves focus in, and closing returns focus to the opener.
export class Inspector extends Component {
  static props = { heading: "" };

  #parts = null;
  #opener = null;

  get body() {
    return this.#build().body;
  }

  render() {
    this.#build().title.textContent = this.heading;
  }

  // show reveals the panel and focuses its heading. opener defaults to the focused element.
  show(opener = globalThis.document.activeElement) {
    this.#opener = opener;
    this.hidden = false;
    this.#build().title.focus();
  }

  close() {
    this.hidden = true;
    this.#opener?.focus?.();
    this.#opener = null;
    this.emit("ps-close");
  }

  #build() {
    if (this.#parts) return this.#parts;
    const id = uid("ps-inspector");
    const title = h("h2", { id, tabindex: "-1" }, this.heading);
    const body = h("div", { class: "ps-inspector-body" });
    this.#parts = { title, body };
    this.replaceChildren(
      h(
        "aside",
        { class: "ps-inspector", "aria-labelledby": id },
        h(
          "div",
          { class: "ps-inspector-head" },
          title,
          h("button", { type: "button", "aria-label": "Close details", onclick: () => this.close() }, "Close"),
        ),
        body,
      ),
    );
    return this.#parts;
  }
}

define("ps-inspector", Inspector);
