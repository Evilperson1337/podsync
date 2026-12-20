import { mount, reset } from "./components/testing/dom.js";
import "./components/app-shell.js";
import "./components/player.js";
import { createStateView } from "./state-view.js";
import { createPlayback } from "./playback.js";
import { createRouter } from "./router.js";
import { ADMINISTRATOR } from "./routes.js";
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);

globalThis.MediaMetadata = class {
  constructor(init) {
    Object.assign(this, init);
  }
};

const EXPIRED = "Playback stopped because your session expired.";
const NIGHT = { feedId: "night shift/2", episodeId: "e#1?x", title: "The long episode", subtitle: "Night Shift" };
const DAWN = { feedId: "dawn", episodeId: "d1", title: "Morning edition", subtitle: "Dawn" };

// setup builds the shell's player as app.js does. The fake API answers /api/me with `me`; a 401
// ends the session the way app.js does, by dispatching ps-session-expired.
function setup({ me = { status: 200 } } = {}) {
  const shell = mount("ps-app-shell");
  const view = createStateView({ shell, location: { pathname: "/app/", search: "" } });
  const player = document.createElement("ps-player");
  shell.player.append(player);
  const calls = [];
  const api = {
    async request(path) {
      calls.push(path);
      if (me.status === 401) document.dispatchEvent(new CustomEvent("ps-session-expired"));
      return me;
    },
  };
  const mediaSession = {
    metadata: null,
    playbackState: "none",
    handlers: {},
    setActionHandler(action, handler) {
      this.handlers[action] = handler;
    },
  };
  const playback = createPlayback({ player, api, view, mediaSession });
  const audio = player.querySelector("audio");
  return { shell, player, audio, playback, mediaSession, calls };
}

const settle = () => new Promise((resolve) => setTimeout(resolve, 0));

// Every text and attribute value under node.
function everything(node) {
  const own = node.attributes ? [...node.attributes.values()] : [];
  return [node.childNodes.length ? "" : node.textContent, ...own, ...node.childNodes.map(everything)].join(" ");
}

function assertForgotten(shell, playback, mediaSession, episode) {
  const audio = shell.player.querySelector("audio");
  assert.equal(playback.current, null);
  assert.equal(audio.paused, true);
  assert.equal(audio.hasAttribute("src"), false, "the download is dropped");
  assert.equal(shell.player.querySelector("ps-player").hidden, true, "the player is hidden");
  const left = everything(shell);
  for (const word of [episode.title, episode.subtitle, "/media"]) assert.ok(!left.includes(word), `"${word}" is gone from the page`);
  assert.equal(mediaSession.metadata, null);
  assert.equal(mediaSession.playbackState, "none");
  for (const action of ["play", "pause", "seekbackward", "seekforward"]) assert.equal(mediaSession.handlers[action], null, action);
}

test("play loads the episode from the admin media route, encoded, and starts it", async () => {
  const { player, audio, playback } = setup();
  await playback.play(NIGHT);
  assert.equal(audio.src, "/api/feeds/night%20shift%2F2/episodes/e%231%3Fx/media");
  assert.equal(audio.paused, false);
  assert.equal(player.hidden, false);
  assert.match(player.textContent, /The long episode/);
  assert.deepEqual(playback.current, NIGHT);
});

test("play shows the episode in the system's media controls", async () => {
  const { playback, mediaSession } = setup();
  await playback.play(NIGHT);
  assert.equal(mediaSession.metadata.title, "The long episode");
  assert.equal(mediaSession.metadata.artist, "Night Shift");
  assert.equal(mediaSession.playbackState, "playing");
  assert.deepEqual(Object.keys(mediaSession.handlers).sort(), ["pause", "play", "seekbackward", "seekforward"]);
});

test("the system's media controls pause, play and skip ten seconds", async () => {
  const { audio, playback, mediaSession } = setup();
  await playback.play(NIGHT);
  audio.duration = 2530;
  audio.currentTime = 100;
  mediaSession.handlers.seekforward({ action: "seekforward" });
  assert.equal(audio.currentTime, 110);
  mediaSession.handlers.seekbackward({ action: "seekbackward", seekOffset: 30 });
  assert.equal(audio.currentTime, 80);
  audio.currentTime = 4;
  mediaSession.handlers.seekbackward({ action: "seekbackward" });
  assert.equal(audio.currentTime, 0);
  mediaSession.handlers.pause();
  assert.equal(audio.paused, true);
  assert.equal(mediaSession.playbackState, "paused");
  await mediaSession.handlers.play();
  assert.equal(audio.paused, false);
});

test("playing another episode replaces the current one", async () => {
  const { shell, audio, playback, mediaSession } = setup();
  await playback.play(NIGHT);
  await playback.play(DAWN);
  assert.equal(audio.src, "/api/feeds/dawn/episodes/d1/media");
  assert.equal(audio.paused, false);
  assert.deepEqual(playback.current, DAWN);
  assert.equal(mediaSession.metadata.title, "Morning edition");
  assert.ok(!everything(shell).includes("The long episode"));
});

test("an expired session stops playback, forgets the episode and says so once", async () => {
  const { shell, player, audio, playback, mediaSession } = setup();
  await playback.play(NIGHT);
  audio.duration = 2530;
  player.position = 65;
  const loads = audio.loads;

  document.dispatchEvent(new CustomEvent("ps-session-expired"));
  assertForgotten(shell, playback, mediaSession, NIGHT);
  assert.equal(audio.loads, loads + 1, "load() without a source aborts the download");
  assert.equal(player.querySelector('input[aria-label="Seek"]').value, "0", "the position is gone");
  assert.equal(shell.announcer.textContent, EXPIRED);

  shell.announcer.textContent = "";
  document.dispatchEvent(new CustomEvent("ps-session-expired"));
  assert.equal(shell.announcer.textContent, "", "announced once");
});

test("an expired session with nothing playing announces nothing", () => {
  const { shell } = setup();
  document.dispatchEvent(new CustomEvent("ps-session-expired"));
  assert.equal(shell.announcer.textContent, "");
});

test("stop, as Sign out calls it, forgets the episode", async () => {
  const { shell, playback, mediaSession } = setup();
  await playback.play(NIGHT);
  playback.stop();
  assertForgotten(shell, playback, mediaSession, NIGHT);
  assert.equal(shell.announcer.textContent, "");
  playback.stop();
  assert.equal(playback.current, null, "stopping twice is harmless");
});

test("Close forgets the episode", async () => {
  const { shell, player, playback, mediaSession } = setup();
  await playback.play(NIGHT);
  player.querySelector('button[aria-label="Close player"]').click();
  assertForgotten(shell, playback, mediaSession, NIGHT);
});

test("a media error caused by an expired session takes the expired-session path", async () => {
  const { shell, audio, playback, mediaSession, calls } = setup({ me: { status: 401 } });
  await playback.play(NIGHT);
  audio.dispatchEvent(new Event("error"));
  await settle();
  assert.deepEqual(calls, ["/api/me"]);
  assertForgotten(shell, playback, mediaSession, NIGHT);
  assert.equal(shell.querySelector("ps-error-panel"), null, "no failure is shown");
  assert.equal(shell.announcer.textContent, EXPIRED);
});

test("any other media error shows a failure in the player, and Retry starts where it stopped", async () => {
  const { player, audio, playback, calls } = setup();
  await playback.play(NIGHT);
  audio.duration = 2530;
  audio.currentTime = 125;
  audio.pause();
  audio.dispatchEvent(new Event("error"));
  await settle();
  assert.deepEqual(calls, ["/api/me"]);
  const panel = player.problem.querySelector("ps-error-panel");
  assert.match(panel.textContent, /This episode could not be played\./);
  assert.deepEqual(playback.current, NIGHT, "the episode stays in the player");

  const loads = audio.loads;
  panel.querySelectorAll("button").find((b) => b.textContent === "Try again").click();
  assert.equal(audio.loads, loads + 1);
  assert.equal(audio.src, "/api/feeds/night%20shift%2F2/episodes/e%231%3Fx/media");
  assert.equal(audio.paused, false);
  assert.equal(player.problem.children.length, 0);
  audio.duration = 2530;
  audio.dispatchEvent(new Event("loadedmetadata"));
  assert.equal(audio.currentTime, 125);
});

test("a media error with the server unreachable says so", async () => {
  const { player, audio, playback } = setup({ me: { status: 0 } });
  await playback.play(NIGHT);
  audio.dispatchEvent(new Event("error"));
  await settle();
  assert.match(player.problem.textContent, /Podsync could not be reached/);
});

test("a failure that arrives after the episode was replaced is dropped", async () => {
  const { player, audio, playback } = setup();
  await playback.play(NIGHT);
  audio.dispatchEvent(new Event("error"));
  await playback.play(DAWN);
  await settle();
  assert.equal(player.problem.children.length, 0);
});

test("playing reports the player's state, and onChange follows every change", async () => {
  const { player, audio, playback } = setup();
  const seen = [];
  const stopWatching = playback.onChange(() => seen.push([playback.current?.episodeId ?? null, playback.playing]));
  assert.equal(playback.playing, false);

  await playback.play(NIGHT);
  assert.equal(playback.playing, true);
  assert.deepEqual(seen.at(-1), ["e#1?x", true]);

  playback.pause();
  assert.equal(audio.paused, true);
  assert.equal(playback.playing, false);
  assert.deepEqual(seen.at(-1), ["e#1?x", false]);

  await playback.resume();
  assert.equal(audio.paused, false, "resume carries on with the same episode");
  assert.deepEqual(playback.current, NIGHT);
  assert.deepEqual(seen.at(-1), ["e#1?x", true]);

  player.querySelector(".ps-player-toggle").click();
  assert.deepEqual(seen.at(-1), ["e#1?x", false], "the player's own button is followed too");

  playback.stop();
  assert.equal(playback.playing, false);
  assert.deepEqual(seen.at(-1), [null, false]);

  stopWatching();
  const count = seen.length;
  await playback.play(DAWN);
  assert.equal(seen.length, count, "a listener that stopped watching hears nothing");
});

test("an expired session reports playback as stopped", async () => {
  const { playback } = setup();
  await playback.play(NIGHT);
  const seen = [];
  playback.onChange(() => seen.push(playback.current));
  document.dispatchEvent(new CustomEvent("ps-session-expired"));
  assert.equal(playback.playing, false);
  assert.deepEqual(seen.at(-1), null);
});

// UI-02: an in-app navigation replaces the stage inside the shell, leaving the one player and its
// audio element playing the same episode.
test("playback continues across an in-app navigation", async (t) => {
  const { shell, player, audio, playback } = setup();
  await playback.play(NIGHT);
  const entries = [new URL("http://admin.example.com/app/")];
  let index = 0;
  const popListeners = new Set();
  const location = {
    get href() { return entries[index].href; },
    get origin() { return entries[index].origin; },
    get pathname() { return entries[index].pathname; },
    get search() { return entries[index].search; },
    assign() {},
  };
  const win = {
    location,
    document: globalThis.document,
    history: {
      pushState(_state, _title, url) {
        entries.splice(index + 1, Infinity, new URL(url, location.href));
        index += 1;
      },
      replaceState(_state, _title, url) {
        entries[index] = new URL(url, location.href);
      },
    },
    addEventListener(type, listener) { if (type === "popstate") popListeners.add(listener); },
    removeEventListener(type, listener) { if (type === "popstate") popListeners.delete(listener); },
  };
  const paths = [];
  const router = createRouter({
    role: ADMINISTRATOR,
    window: win,
    render(state) {
      paths.push(state.path);
      const heading = document.createElement("h1");
      shell.stage.replaceChildren(heading);
      return { heading };
    },
  });
  t.after(() => router.stop());
  router.start();
  router.navigate("/app/feeds/news");

  assert.deepEqual(paths, ["/app/", "/app/feeds/news"], "the router drew both pages");
  assert.equal(shell.player.contains(player), true, "the player stays in the shell, outside the replaced stage");
  assert.equal(player.querySelector("audio"), audio, "navigation keeps the same audio element");
  assert.equal(audio.paused, false, "playback keeps going");
  assert.equal(audio.getAttribute("src"), "/api/feeds/night%20shift%2F2/episodes/e%231%3Fx/media");
  assert.deepEqual(playback.current, NIGHT);
});
