import { Component, define, h } from "./base.js";

// formValues reads the named controls of a form: checkboxes as booleans, radios by the checked
// one, everything else by value.
export function formValues(form) {
  const values = {};
  for (const control of form.querySelectorAll("[name]")) {
    const name = control.getAttribute("name");
    const type = control.getAttribute("type");
    if (type === "checkbox") values[name] = Boolean(control.checked);
    else if (type === "radio") {
      if (control.checked) values[name] = control.value;
    } else values[name] = control.value;
  }
  return values;
}

// ps-revision-form wraps the screen's own <form>. It remembers the revision the values came from
// (baseRevision) and whether the user has edited them. When the server reports a newer revision
// (serverRevision) while there are edits, it enters a conflict: it says so, keeps the edits, and
// refuses to save until the screen reloads and sets a new baseRevision. It never overwrites.
//
// Setting baseRevision means "the form now shows this revision": it clears dirty and conflict.
export class RevisionForm extends Component {
  #base = "";
  #server = "";
  #dirty = false;
  #conflict = false;
  #message = null;
  #form = null;

  get baseRevision() {
    return this.#base;
  }
  set baseRevision(revision) {
    this.#base = String(revision ?? "");
    this.#server = "";
    this.#dirty = false;
    this.#setConflict(false);
  }

  get serverRevision() {
    return this.#server;
  }
  set serverRevision(revision) {
    this.#server = String(revision ?? "");
    this.#check();
  }

  get dirty() {
    return this.#dirty;
  }

  get conflict() {
    return this.#conflict;
  }

  connectedCallback() {
    if (this.#form) return;
    this.#form = this.querySelector("form");
    if (!this.#form) throw new Error("ps-revision-form needs a <form> child");
    this.#message = h(
      "div",
      { class: "ps-conflict tone-warning", role: "alert", tabindex: "-1", hidden: true },
      h("p", {}),
      h("button", { type: "button", onclick: () => this.emit("ps-reload", { revision: this.#server }) }, "Load the latest version"),
    );
    this.#form.prepend(this.#message);
    const edited = () => {
      this.#dirty = true;
      this.toggleAttribute("data-dirty", true);
      this.#check();
    };
    this.#form.addEventListener("input", edited);
    this.#form.addEventListener("change", edited);
    this.#form.addEventListener("submit", (event) => {
      event.preventDefault();
      if (this.#conflict) {
        this.#message.focus();
        return;
      }
      this.emit("ps-save", { revision: this.#base, values: formValues(this.#form) });
    });
  }

  #check() {
    this.#setConflict(this.#dirty && this.#server !== "" && this.#server !== this.#base);
  }

  #setConflict(on) {
    const entering = on && !this.#conflict;
    this.#conflict = on;
    this.toggleAttribute("data-dirty", this.#dirty);
    if (!this.#message) return;
    this.#message.hidden = !on;
    this.#message.querySelector("p").textContent = on
      ? `Someone saved a newer version (revision ${this.#server}) while you were editing. Your changes are still here and have not been saved. Copy anything you need, then load the latest version.`
      : "";
    if (entering) this.emit("ps-conflict", { baseRevision: this.#base, serverRevision: this.#server });
  }
}

define("ps-revision-form", RevisionForm);
