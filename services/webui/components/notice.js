import { Component, define, h } from "./base.js";

// PREFIXES gives every tone a visible word, so the tone never rests on colour alone.
export const PREFIXES = { info: "Note", success: "Done", warning: "Warning", danger: "Error" };

// ps-notice is a toast (transient) or a banner (persistent condition). Danger notices interrupt
// with role=alert; every other notice is announced politely with role=status.
export class Notice extends Component {
  static props = { kind: "toast", tone: "info", message: "", dismissible: true };

  render() {
    const tone = Object.hasOwn(PREFIXES, this.tone) ? this.tone : "info";
    const kind = this.kind === "banner" ? "banner" : "toast";
    this.paint(
      h(
        "div",
        { class: `ps-notice ps-notice-${kind} tone-${tone}`, role: tone === "danger" ? "alert" : "status" },
        h("p", {}, h("strong", {}, `${PREFIXES[tone]}: `), this.message),
        this.dismissible &&
          h("button", { type: "button", class: "ps-notice-dismiss", "data-key": "dismiss", onclick: () => this.dismiss() }, "Dismiss"),
      ),
    );
  }

  dismiss() {
    this.hidden = true;
    this.emit("ps-dismiss");
  }
}

define("ps-notice", Notice);
