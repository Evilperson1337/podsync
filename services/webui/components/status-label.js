import { Component, define, h } from "./base.js";

// STATUSES is the one table of status words. Tone only adds colour; the text always carries the
// meaning. "unconfirmed" is a warning: an outcome nobody has read back is never success.
export const STATUSES = {
  new: { text: "New", tone: "neutral" },
  planned: { text: "Planned", tone: "neutral" },
  queued: { text: "Queued", tone: "neutral" },
  running: { text: "Running", tone: "info" },
  downloading: { text: "Downloading", tone: "info" },
  processing: { text: "Processing", tone: "info" },
  stored: { text: "Stored, not yet published", tone: "info" },
  downloaded: { text: "Downloaded", tone: "success" },
  published: { text: "Published", tone: "success" },
  succeeded: { text: "Succeeded", tone: "success" },
  unconfirmed: { text: "Not confirmed yet", tone: "warning" },
  skipped: { text: "Skipped", tone: "neutral" },
  cleaned: { text: "Removed from storage", tone: "neutral" },
  cancelled: { text: "Cancelled", tone: "neutral" },
  disabled: { text: "Disabled", tone: "neutral" },
  error: { text: "Failed", tone: "danger" },
  failed: { text: "Failed", tone: "danger" },
};

// statusInfo returns the label for a status; an unknown status shows its raw text, neutral.
export function statusInfo(status) {
  return Object.hasOwn(STATUSES, status) ? STATUSES[status] : { text: String(status ?? ""), tone: "neutral" };
}

export class StatusLabel extends Component {
  static props = { status: "" };

  render() {
    const { text, tone } = statusInfo(this.status);
    this.paint(h("span", { class: `ps-status tone-${tone}` }, text));
  }
}

define("ps-status-label", StatusLabel);
