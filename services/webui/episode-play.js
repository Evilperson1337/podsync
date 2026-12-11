// The Episode details action that plays the episode in the shell's player. It looks the episode up
// first, for its real title and whether its media is stored here to play. The rest of the
// workspace arrives with P4-6.
import { h, uid } from "./components/base.js";
import { fromOutcome, stateOf } from "./states.js";

/**
 * playAction returns the element that holds the episode's title and its Play button, filled in
 * once the lookup answers. Lookup problems are drawn by the shared state renderer.
 * @param {{feedId: string, episodeId: string, api: {request: Function}, states: {render: Function},
 *   playback: {play: Function}}} options
 */
export function playAction({ feedId, episodeId, api, states, playback }) {
  const host = h("div", { class: "ps-page-play" });

  async function lookup() {
    states.render(stateOf("loading", { label: "episode" }), { host });
    const outcome = await api.request(`/api/feeds/${encodeURIComponent(feedId)}/episodes`);
    // A 401 has already ended the session, and the shell shows why.
    if (outcome.status === 401) return;
    // With nothing loaded, a lost connection is a failure here, not the offline banner.
    const state = outcome.status === 0 ? stateOf("failure", { message: "Podsync could not be reached.", retryable: true }) : fromOutcome(outcome, { items: () => null });
    if (state) return states.render(state, { host, onAction: lookup });

    const episode = outcome.body?.episodes?.find((e) => e.id === episodeId);
    if (!episode) {
      return states.render(stateOf("empty", { heading: "Episode not found", message: `The feed ${feedId} has no episode ${episodeId}.` }), { host });
    }
    host.replaceChildren(...view(episode));
  }

  function view(episode) {
    const title = episode.title || episodeId;
    const heading = h("h2", {}, title);
    if (!episode.downloaded) {
      const why = h("p", { id: uid("ps-play-why"), class: "ps-muted" }, "This episode's media is not downloaded yet, so it cannot be played.");
      return [heading, h("div", { class: "ps-page-actions" }, h("button", { type: "button", disabled: true, "aria-describedby": why.id }, "Play")), why];
    }
    const play = () => playback.play({ feedId, episodeId, title, subtitle: feedId });
    return [heading, h("div", { class: "ps-page-actions" }, h("button", { type: "button", class: "ps-primary", onclick: play }, "Play"))];
  }

  lookup();
  return host;
}
