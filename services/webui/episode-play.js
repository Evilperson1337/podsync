// The Episode details action that plays the episode in the shell's player. It looks the episode up
// first, for its real title and whether its media is stored here to play. The rest of the
// workspace arrives with P4-6.
import { h, uid } from "./components/base.js";
import { fromOutcome, stateOf } from "./states.js";

/**
 * playAction returns the element that holds the episode's title and its Play button, filled in
 * once the lookup answers. Lookup problems are drawn by the shared state renderer.
 * The player's subtitle is the feed's title (feeds.js), or its ID when the title cannot be had.
 * @param {{feedId: string, episodeId: string, api: {request: Function}, states: {render: Function},
 *   playback: {play: Function}, feeds: {title: (feedId: string) => Promise<string>}}} options
 */
export function playAction({ feedId, episodeId, api, states, playback, feeds }) {
  const host = h("div", { class: "ps-page-play" });

  async function lookup() {
    states.render(stateOf("loading", { label: "episode" }), { host });
    const [outcome, feedTitle] = await Promise.all([api.request(`/api/feeds/${encodeURIComponent(feedId)}/episodes`), feeds.title(feedId)]);
    // A 401 has already ended the session, and the shell shows why.
    if (outcome.status === 401) return;
    // With nothing loaded, a lost connection is a failure here, not the offline banner.
    const state = outcome.status === 0 ? stateOf("failure", { message: "Podsync could not be reached.", retryable: true }) : fromOutcome(outcome, { items: () => null });
    if (state) return states.render(state, { host, onAction: lookup });

    const episode = outcome.body?.episodes?.find((e) => e.id === episodeId);
    if (!episode) {
      return states.render(stateOf("empty", { heading: "Episode not found", message: `The feed ${feedId} has no episode ${episodeId}.` }), { host });
    }
    host.replaceChildren(...view(episode, feedTitle));
  }

  function view(episode, feedTitle) {
    const title = episode.title || episodeId;
    const heading = h("h2", {}, title);
    if (!episode.downloaded) {
      const why = h("p", { id: uid("ps-play-why"), class: "ps-muted" }, "This episode's media is not downloaded yet, so it cannot be played.");
      return [heading, h("div", { class: "ps-page-actions" }, h("button", { type: "button", disabled: true, "aria-describedby": why.id }, "Play")), why];
    }
    const play = () => playback.play({ feedId, episodeId, title, subtitle: feedTitle });
    return [heading, h("div", { class: "ps-page-actions" }, h("button", { type: "button", class: "ps-primary", onclick: play }, "Play"))];
  }

  lookup();
  return host;
}
