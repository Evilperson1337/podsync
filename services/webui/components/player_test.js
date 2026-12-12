import { change, events, mount, press, reset } from "./testing/dom.js";
import "./player.js";
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);

const EPISODE = { title: "The long episode", subtitle: "Night Shift", src: "/api/feeds/night/episodes/e%201/media" };

function setup() {
  const el = mount("ps-player");
  const audio = el.querySelector("audio");
  const toggle = el.querySelector(".ps-player-toggle");
  const seek = el.querySelector('input[aria-label="Seek"]');
  const close = el.querySelector('button[aria-label="Close player"]');
  return { el, audio, toggle, seek, close };
}

// media plays the browser's part: the media's length becomes known and time passes.
function media(audio, { duration, at = 0 }) {
  audio.duration = duration;
  audio.dispatchEvent(new Event("loadedmetadata"));
  audio.currentTime = at;
  audio.dispatchEvent(new Event("timeupdate"));
}

// Every text and attribute value in the element, to prove something is gone from the page.
function everything(node) {
  const own = node.attributes ? [...node.attributes.values()] : [];
  return [node.childNodes.length ? "" : node.textContent, ...own, ...node.childNodes.map(everything)].join(" ");
}

test("is hidden until an episode is loaded, then shows it with native controls", () => {
  const { el, audio, toggle, seek, close } = setup();
  assert.equal(el.hidden, true);
  assert.equal(audio.hasAttribute("controls"), false, "the player draws its own controls");

  el.load(EPISODE);
  assert.equal(el.hidden, false);
  assert.equal(audio.src, EPISODE.src);
  assert.match(el.textContent, /The long episode/);
  assert.match(el.textContent, /Night Shift/);
  for (const button of [toggle, close]) {
    assert.equal(button.tagName, "BUTTON");
    assert.equal(button.getAttribute("type"), "button");
  }
  assert.equal(seek.getAttribute("type"), "range");
  assert.equal(toggle.textContent, "Play");
});

test("the toggle plays and pauses, names the action it takes, and reports each change", async () => {
  const { el, audio, toggle } = setup();
  const states = events(el, "ps-player-state");
  el.load(EPISODE);
  toggle.click();
  await Promise.resolve();
  assert.equal(audio.paused, false);
  assert.equal(toggle.textContent, "Pause");
  toggle.click();
  assert.equal(audio.paused, true);
  assert.equal(toggle.textContent, "Play");
  assert.deepEqual(states.slice(-2), [
    { playing: true, ended: false, error: false },
    { playing: false, ended: false, error: false },
  ]);

  audio.dispatchEvent(new Event("ended"));
  audio.dispatchEvent(new Event("error"));
  assert.deepEqual(states.slice(-2), [
    { playing: false, ended: true, error: false },
    { playing: false, ended: false, error: true },
  ]);
});

test("a refused play leaves the player paused without throwing", async () => {
  const { el, audio } = setup();
  el.load(EPISODE);
  audio.play = () => Promise.reject(Object.assign(new Error("no gesture"), { name: "NotAllowedError" }));
  await el.play();
  assert.equal(el.querySelector(".ps-player-toggle").textContent, "Play");
});

test("the seek slider reads elapsed of total and moves playback", () => {
  const { el, audio, seek } = setup();
  el.load(EPISODE);
  assert.equal(seek.disabled, true, "nothing to seek before the length is known");

  media(audio, { duration: 2530, at: 65 });
  assert.equal(seek.disabled, false);
  assert.equal(seek.getAttribute("max"), "2530");
  assert.equal(seek.value, "65");
  assert.equal(seek.getAttribute("aria-valuetext"), "1:05 of 42:10");
  assert.equal(el.querySelector(".ps-player-time").textContent, "1:05 / 42:10");

  change(seek, "600");
  assert.equal(audio.currentTime, 600);
  assert.equal(seek.getAttribute("aria-valuetext"), "10:00 of 42:10");
  el.position = 610;
  assert.equal(audio.currentTime, 610);
  assert.equal(el.position, 610);
});

test("arrow keys on the slider skip five seconds from where playback is", () => {
  const { el, audio, seek } = setup();
  el.load(EPISODE);
  media(audio, { duration: 2530, at: 65.8 });
  assert.equal(press(seek, "ArrowRight").defaultPrevented, true);
  assert.equal(audio.currentTime, 70.8);
  press(seek, "ArrowDown");
  press(seek, "ArrowLeft");
  assert.equal(audio.currentTime, 60.8);
  audio.currentTime = 2;
  press(seek, "ArrowLeft");
  assert.equal(audio.currentTime, 0, "not before the start");
  audio.currentTime = 2528;
  press(seek, "ArrowUp");
  assert.equal(audio.currentTime, 2530, "not past the end");
  assert.equal(press(seek, "Home").defaultPrevented, false, "other keys are the slider's own");
});

test("load starts at the given position once the media's length is known", () => {
  const { el, audio } = setup();
  el.load({ ...EPISODE, at: 125 });
  audio.duration = 2530;
  audio.dispatchEvent(new Event("loadedmetadata"));
  assert.equal(audio.currentTime, 125);
});

test("loading the same address again starts it over, as a retry", () => {
  const { el, audio } = setup();
  el.load(EPISODE);
  const before = audio.loads;
  el.problem.append(document.createElement("p"));
  el.load(EPISODE);
  assert.equal(audio.loads, before + 1);
  assert.equal(el.problem.children.length, 0, "a new load clears the last failure");
});

test("clear stops, aborts the download and leaves nothing of the episode in the page", async () => {
  const { el, audio, seek } = setup();
  el.load(EPISODE);
  await el.play();
  media(audio, { duration: 2530, at: 65 });
  el.problem.append(document.createElement("p"));
  const loads = audio.loads;
  const shown = everything(el);
  for (const word of ["long episode", "Night Shift", "/media", "1:05", "42:10"]) assert.ok(shown.includes(word), `"${word}" is shown first`);

  el.clear();
  assert.equal(audio.paused, true);
  assert.equal(audio.hasAttribute("src"), false);
  assert.equal(audio.loads, loads + 1, "load() without a source stops the download");
  assert.equal(el.hidden, true);
  assert.equal(el.problem.children.length, 0);
  assert.equal(seek.value, "0");
  const left = everything(el);
  for (const word of ["long episode", "Night Shift", "/media", "night", "1:05", "42:10"]) assert.ok(!left.includes(word), `"${word}" is gone`);
});

test("Close clears the player and says so", async () => {
  const { el, audio, close } = setup();
  const closes = events(el, "ps-close");
  el.load(EPISODE);
  await el.play();
  close.click();
  assert.equal(closes.length, 1);
  assert.equal(audio.paused, true);
  assert.equal(audio.hasAttribute("src"), false);
  assert.equal(el.hidden, true);
  assert.ok(!everything(el).includes("long episode"));
});
