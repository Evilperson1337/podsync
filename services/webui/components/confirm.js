import { Component, define, h, uid } from "./base.js";

// ps-confirm asks a consequential question in a native modal <dialog>. open() resolves true only
// when the user confirms; Cancel, Escape and closing resolve false. Focus returns to whatever had
// it before. A destructive question starts on Cancel, so Enter does not destroy.
export class Confirm extends Component {
  #parts = null;
  #pending = null;

  open({ title, message = "", confirmLabel = "Confirm", cancelLabel = "Cancel", destructive = false }) {
    const parts = this.#build();
    if (parts.dialog.open) parts.dialog.close("cancel");
    parts.title.textContent = title;
    parts.message.textContent = message;
    parts.confirm.textContent = confirmLabel;
    parts.cancel.textContent = cancelLabel;
    parts.confirm.classList.toggle("is-destructive", destructive);
    parts.dialog.returnValue = "";
    const opener = globalThis.document.activeElement;
    parts.dialog.showModal();
    (destructive ? parts.cancel : parts.confirm).focus();
    return new Promise((resolve) => {
      this.#pending = (confirmed) => {
        opener?.focus?.();
        resolve(confirmed);
      };
    });
  }

  // close withdraws an open question, which resolves false as Cancel would.
  close() {
    if (this.#parts?.dialog.open) this.#parts.dialog.close("cancel");
  }

  #build() {
    if (this.#parts) return this.#parts;
    const titleId = uid("ps-confirm-title");
    const messageId = uid("ps-confirm-message");
    const parts = {
      title: h("h2", { id: titleId }),
      message: h("p", { id: messageId }),
      cancel: h("button", { type: "button", onclick: () => parts.dialog.close("cancel") }),
      confirm: h("button", { type: "button", class: "ps-primary", onclick: () => parts.dialog.close("confirm") }),
    };
    parts.dialog = h(
      "dialog",
      {
        class: "ps-confirm",
        "aria-labelledby": titleId,
        "aria-describedby": messageId,
        onclose: () => {
          const settle = this.#pending;
          this.#pending = null;
          settle?.(parts.dialog.returnValue === "confirm");
        },
      },
      parts.title,
      parts.message,
      h("div", { class: "ps-dialog-actions" }, parts.cancel, parts.confirm),
    );
    this.replaceChildren(parts.dialog);
    this.#parts = parts;
    return parts;
  }
}

define("ps-confirm", Confirm);
