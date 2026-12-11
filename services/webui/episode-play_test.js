import { mount, reset } from "./components/testing/dom.js";
import "./components/app-shell.js";
import { createStateView } from "./state-view.js";
import { playAction } from "./episode-play.js";
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);

const EPISODES = {
  status: 200,
  ok: true,
  body: {
    episodes: [
      { id: "e 1", title: "The long episode", downloaded: true },
      { id: "e2", title: "Still waiting", downloaded: false },
    ],
  },
};

// setup draws the action on a stage. answers are the API's replies in order.
function setup({ episodeId = "e 1", answers = [EPISODES], titles = { "night shift": "The Night Shift" } } = {}) {
  const shell = mount("ps-app-shell");
  const states = createStateView({ shell, location: { pathname: "/app/", search: "" } });
  const calls = [];
  const api = { request: async (path) => (calls.push(path), answers.shift()) };
  const played = [];
  const playback = { play: (episode) => played.push(episode) };
  const feeds = { title: async (id) => titles[id] ?? id };
  const host = playAction({ feedId: "night shift", episodeId, api, states, playback, feeds });
  shell.stage.append(host);
  return { host, calls, played };
}

const settle = () => new Promise((resolve) => setTimeout(resolve, 0));
const playButton = (host) => host.querySelectorAll("button").find((b) => b.textContent === "Play");

test("looks the episode up and plays it with its real title", async () => {
  const { host, calls, played } = setup();
  assert.ok(host.querySelector("ps-skeleton"), "loading while the lookup runs");
  await settle();
  assert.deepEqual(calls, ["/api/feeds/night%20shift/episodes"]);
  assert.equal(host.querySelector("h2").textContent, "The long episode");
  const play = playButton(host);
  assert.equal(play.disabled, false);
  play.click();
  assert.deepEqual(played, [{ feedId: "night shift", episodeId: "e 1", title: "The long episode", subtitle: "The Night Shift" }]);
});

test("the subtitle is the feed ID when the feed's title is not known", async () => {
  const { host, played } = setup({ titles: {} });
  await settle();
  playButton(host).click();
  assert.equal(played[0].subtitle, "night shift");
});

test("Play is disabled, and says why, when the media is not downloaded", async () => {
  const { host, played } = setup({ episodeId: "e2" });
  await settle();
  const play = playButton(host);
  assert.equal(play.disabled, true);
  const why = host.querySelector(`#${play.getAttribute("aria-describedby")}`);
  assert.match(why.textContent, /not downloaded yet, so it cannot be played/);
  play.click();
  assert.deepEqual(played, []);
});

test("an episode the feed does not have is reported, with nothing to play", async () => {
  const { host } = setup({ episodeId: "gone" });
  await settle();
  assert.match(host.querySelector("ps-empty-state").textContent, /Episode not found/);
  assert.equal(playButton(host), undefined);
});

test("a failed lookup is drawn by the shared renderer and Retry looks again", async () => {
  const failure = { status: 503, ok: false, body: { error: { message: "Storage is unavailable." }, correlation_id: "c-1" } };
  const { host, calls } = setup({ answers: [failure, EPISODES] });
  await settle();
  const panel = host.querySelector("ps-error-panel");
  assert.match(panel.textContent, /Storage is unavailable\./);
  panel.querySelectorAll("button").find((b) => b.textContent === "Try again").click();
  await settle();
  assert.equal(calls.length, 2);
  assert.ok(playButton(host));
});

test("a lost connection is a failure with Retry, not a blank space", async () => {
  const { host } = setup({ answers: [{ status: 0, ok: false, body: null }] });
  await settle();
  assert.match(host.querySelector("ps-error-panel").textContent, /Podsync could not be reached\./);
});

test("an expired session leaves the action alone for the shell to replace", async () => {
  const { host } = setup({ answers: [{ status: 401, ok: false, body: null }] });
  await settle();
  assert.ok(host.querySelector("ps-skeleton"));
  assert.equal(host.querySelector("ps-empty-state"), null);
});
