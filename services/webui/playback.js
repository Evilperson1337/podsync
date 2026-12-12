// What plays in the shell's player, and what stops it. The player (components/player.js) lives in
// the shell's player region and is never re-rendered, so playback carries on across navigation.
//
// Media is protected: it comes only from the admin server's own media route, and when the session
// ends (ps-session-expired, dispatched by app.js) playback stops and nothing about the episode is
// kept: not its address, not its title, not its position, and not the system's media controls.
// Signing in again resumes nothing.
import { stateOf } from "./states.js";

const SKIP_SECONDS = 10;

/**
 * @typedef {{feedId: string, episodeId: string, title: string, subtitle: string}} Episode
 *
 * createPlayback drives one ps-player.
 * @param {{player: import("./components/player.js").Player,
 *   api: {request: (path: string) => Promise<{status: number}>},
 *   view: {render: Function, announce: (text: string) => void},
 *   document?: Document, mediaSession?: MediaSession}} options
 *   view is the shared state renderer (state-view.js); mediaSession is the browser's, when it has one.
 */
export function createPlayback({ player, api, view, document = globalThis.document, mediaSession = globalThis.navigator?.mediaSession }) {
  /** @type {Readonly<Episode> | null} */
  let current = null;
  let playing = false;
  const listeners = new Set();
  const changed = () => listeners.forEach((listener) => listener());

  const handlers = {
    play: () => player.play(),
    pause: () => player.pause(),
    seekbackward: (details) => (player.position = Math.max(0, player.position - (details?.seekOffset ?? SKIP_SECONDS))),
    seekforward: (details) => (player.position = player.position + (details?.seekOffset ?? SKIP_SECONDS)),
  };

  // system shows the episode in the system's media controls (lock screen, media keys), or
  // withdraws it there when episode is null.
  function system(episode) {
    if (!mediaSession) return;
    mediaSession.metadata = episode ? new MediaMetadata({ title: episode.title, artist: episode.subtitle }) : null;
    for (const [action, handler] of Object.entries(handlers)) mediaSession.setActionHandler(action, episode ? handler : null);
    if (!episode) mediaSession.playbackState = "none";
  }

  function start(episode, at = 0) {
    current = episode;
    playing = false;
    player.load({ title: episode.title, subtitle: episode.subtitle, src: mediaPath(episode), at });
    system(episode);
    changed();
    return player.play();
  }

  /**
   * play starts an episode from the beginning, in place of whatever was playing.
   * @param {Episode} episode
   */
  function play({ feedId, episodeId, title, subtitle = "" }) {
    return start(Object.freeze({ feedId, episodeId, title, subtitle }));
  }

  // stop ends playback and forgets the episode. It is safe to call with nothing playing.
  function stop() {
    current = null;
    playing = false;
    player.clear();
    system(null);
    changed();
  }

  // A failed episode either means the session has ended, which /api/me answers with a 401 that
  // ends it for the whole shell (and so stops playback here before the answer arrives), or a real
  // failure, shown in the player with Retry, which starts again where it stopped.
  async function failed() {
    const episode = current;
    const at = player.position;
    const outcome = await api.request("/api/me");
    if (current !== episode) return;
    const message = outcome.status === 0 ? "Podsync could not be reached, so the episode stopped." : "This episode could not be played.";
    view.render(stateOf("failure", { message, retryable: true }), { host: player.problem, onAction: () => start(episode, at) });
  }

  player.addEventListener("ps-player-state", (event) => {
    if (!current) return;
    playing = event.detail.playing;
    if (mediaSession) mediaSession.playbackState = playing ? "playing" : "paused";
    if (event.detail.error) failed();
    changed();
  });
  player.addEventListener("ps-close", stop);
  document.addEventListener("ps-session-expired", () => {
    const wasPlaying = current !== null;
    stop();
    if (wasPlaying) view.announce("Playback stopped because your session expired.");
  });

  return {
    play,
    stop,
    /** pause and resume act on the episode in the player, where it is. */
    pause: () => player.pause(),
    resume: () => player.play(),
    /** The episode in the player, or null. */
    get current() {
      return current;
    },
    /** Whether the episode in the player is playing now, rather than paused or stopped. */
    get playing() {
      return playing;
    },
    /**
     * onChange calls listener whenever the episode in the player or whether it plays changes, and
     * returns the function that stops the calls.
     * @param {() => void} listener
     */
    onChange(listener) {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
  };
}

// mediaPath is the admin server's whole-episode route, which serves ranges so the browser can seek.
export function mediaPath({ feedId, episodeId }) {
  return `/api/feeds/${encodeURIComponent(feedId)}/episodes/${encodeURIComponent(episodeId)}/media`;
}
