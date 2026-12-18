import { Component, define, h, uid } from "./base.js";

// ps-account-menu is a disclosure: a button showing who is signed in that opens a small panel
// with the role and Sign out. Escape or a click elsewhere closes it; Escape returns focus to the
// button.
export class AccountMenu extends Component {
  static props = { name: "", userRole: "" };

  #open = false;
  #panelId = uid("ps-account");
  #outside = (event) => {
    if (this.#open && !this.contains(event.target)) this.setOpen(false);
  };

  connectedCallback() {
    super.connectedCallback();
    globalThis.document.addEventListener("click", this.#outside);
  }

  disconnectedCallback() {
    globalThis.document.removeEventListener("click", this.#outside);
  }

  render() {
    this.paint(
      h(
        "div",
        {
          class: "ps-account-menu",
          onkeydown: (event) => {
            if (event.key === "Escape" && this.#open) {
              this.setOpen(false);
              this.querySelector(".ps-account-button").focus();
            }
          },
        },
        h(
          "button",
          {
            type: "button",
            class: "ps-account-button",
            "data-key": "toggle",
            "aria-expanded": String(this.#open),
            "aria-controls": this.#panelId,
            onclick: () => this.setOpen(!this.#open),
          },
          this.name || "Account",
        ),
        h(
          "div",
          { id: this.#panelId, class: "ps-account-panel", hidden: !this.#open },
          this.userRole && h("p", {}, "Signed in as ", h("strong", {}, this.userRole)),
          h("button", { type: "button", "data-key": "sign-out", onclick: () => this.signOut() }, "Sign out"),
        ),
      ),
    );
  }

  // setOpen updates the disclosure in place: re-rendering would detach the button a click came
  // from, and the document listener would then read that click as outside.
  setOpen(open) {
    this.#open = open;
    this.querySelector(".ps-account-button").setAttribute("aria-expanded", String(open));
    this.querySelector(".ps-account-panel").hidden = !open;
    if (open) this.querySelector('[data-key="sign-out"]').focus();
  }

  signOut() {
    this.setOpen(false);
    this.emit("ps-sign-out");
  }
}

define("ps-account-menu", AccountMenu);
