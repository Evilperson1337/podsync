import { Component, define, h, uid } from "./base.js";
import { formatDate, formatDuration } from "./format.js";
import "./status-label.js";

const COLUMNS = ["Title", "Published", "Duration", "Status", "Listen"];

// ps-episode-table is a real table of episodes keyed by stable id. Each title links to the
// episode's page (href, built by the screen), and each row offers Play, which asks the screen to
// play the episode; Play is disabled, with the reason beside it, when the episode is not playable.
// Below 850px the cells stack, labelled by data-label.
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
    const title = episode.title || "Untitled episode";
    const status = globalThis.document.createElement("ps-status-label");
    status.status = episode.status;
    return h(
      "tr",
      { "data-episode-id": episode.id },
      h("th", { scope: "row", "data-label": "Title" }, h("a", { href: episode.href, "data-key": `open-${episode.id}` }, title)),
      h("td", { "data-label": "Published" }, episode.published ? h("time", { datetime: episode.published }, formatDate(episode.published)) : "—"),
      h("td", { "data-label": "Duration" }, episode.duration === undefined || episode.duration === null ? "—" : formatDuration(episode.duration)),
      h("td", { "data-label": "Status" }, status),
      h("td", { "data-label": "Listen" }, this.play(episode, title)),
    );
  }

  play(episode, title) {
    const label = `Play ${title}`;
    if (episode.playable) {
      return h("button", { type: "button", class: "ps-play", "data-key": `play-${episode.id}`, "aria-label": label, onclick: () => this.emit("ps-play-episode", { id: episode.id }) }, "Play");
    }
    const why = h("span", { id: uid("ps-play-why"), class: "ps-play-why" }, "Not downloaded yet");
    return [h("button", { type: "button", class: "ps-play", disabled: true, "aria-label": label, "aria-describedby": why.id }, "Play"), " ", why];
  }
}

define("ps-episode-table", EpisodeTable);
