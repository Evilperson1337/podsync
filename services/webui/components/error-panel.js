import { Component, define, h } from "./base.js";

// errorDetails reads the API's error body, {"error": {"kind", "message", ...}, "correlation_id"},
// as written by pkg/apierror. Anything else yields a generic message and no reference.
export function errorDetails(body) {
  const message = body?.error?.message;
  return {
    message: typeof message === "string" && message ? message : "Something went wrong.",
    correlationId: typeof body?.correlation_id === "string" ? body.correlation_id : "",
  };
}

// ps-error-panel reports a failure with its correlation id, which the user can copy into a
// support request, and an optional retry.
export class ErrorPanel extends Component {
  static props = { message: "", correlationId: "", retryable: false };

  render() {
    const status = h("span", { class: "ps-error-copied", role: "status" });
    const copy = async () => {
      try {
        await globalThis.navigator.clipboard.writeText(this.correlationId);
        status.textContent = "Reference copied.";
      } catch {
        status.textContent = "Copy failed; select the reference to copy it.";
      }
    };
    this.paint(
      h(
        "div",
        { class: "ps-error-panel tone-danger", role: "alert" },
        h("p", {}, h("strong", {}, "Error: "), this.message || "Something went wrong."),
        this.correlationId &&
          h(
            "p",
            { class: "ps-error-reference" },
            "Reference ",
            h("code", {}, this.correlationId),
            " ",
            h("button", { type: "button", "data-key": "copy", onclick: copy }, "Copy reference"),
            " ",
            status,
          ),
        this.retryable && h("button", { type: "button", "data-key": "retry", onclick: () => this.emit("ps-retry") }, "Try again"),
      ),
    );
  }
}

define("ps-error-panel", ErrorPanel);
