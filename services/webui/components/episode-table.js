import { Component, define, h } from "./base.js";
import { formatDate, formatDuration } from "./format.js";
import "./status-label.js";

const COLUMNS = ["Title", "Published", "Duration", "Status"];

// ps-episode-table is a real table of episodes keyed by stable id. Each title is a button that
// asks the screen to open the episode. Below 850px the cells stack, labelled by data-label.
export class EpisodeTable extends Component {
  static props = { episodes: [], caption: "Episodes" };

  render() {
    const rows = this.episodes.length
      ? this.episodes.map((episode) => this.row(episode))
      : [h("tr", {}, h("td", { class: "ps-table-empty", colspan: COLUMNS.length }, "No episodes yet."))];
    this.paint(
      h(
        "table",
        { class: "ps-episode-table" },
        h("caption", {}, this.caption),
        h("thead", {}, h("tr", {}, COLUMNS.map((name) => h("th", { scope: "col" }, name)))),
        h("tbody", {}, rows),
      ),
    );
  }

  row(episode) {
    const status = globalThis.document.createElement("ps-status-label");
    status.status = episode.status;
    return h(
      "tr",
      { "data-episode-id": episode.id },
      h(
        "th",
        { scope: "row", "data-label": "Title" },
        h(
          "button",
          { type: "button", class: "ps-link-button", "data-key": `open-${episode.id}`, onclick: () => this.emit("ps-open-episode", { id: episode.id }) },
          episode.title || "Untitled episode",
        ),
      ),
      h("td", { "data-label": "Published" }, episode.published ? h("time", { datetime: episode.published }, formatDate(episode.published)) : "—"),
      h("td", { "data-label": "Duration" }, episode.duration === undefined || episode.duration === null ? "—" : formatDuration(episode.duration)),
      h("td", { "data-label": "Status" }, status),
    );
  }
}

define("ps-episode-table", EpisodeTable);
