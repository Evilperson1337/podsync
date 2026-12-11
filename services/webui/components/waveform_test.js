import { events, mount, press, reset } from "./testing/dom.js";
import "./waveform.js";
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);

const peaks = [0.1, 0.5, 1, 0.4];

test("draws one bar per peak as an image summarised by its duration", () => {
  const el = mount("ps-waveform", { peaks, duration: 125, label: "Episode audio" });
  const image = el.querySelector("svg");
  assert.equal(image.getAttribute("role"), "img");
  assert.equal(image.getAttribute("aria-label"), "Episode audio, 2:05 long");
  assert.equal(el.querySelectorAll("rect").length, 4);
  assert.equal(el.querySelectorAll("[role=slider]").length, 0);
});

test("a selected range highlights its bars and is read out", () => {
  const el = mount("ps-waveform", { peaks, duration: 40, range: [10, 20] });
  assert.equal(el.querySelectorAll("rect.is-selected").length, 1);
  assert.match(el.querySelector("svg").getAttribute("aria-label"), /selected 0:10 to 0:20$/);
  assert.equal(el.querySelector(".ps-waveform-range").textContent, "0:10 – 0:20");
});

test("range handles are sliders bounded by each other", () => {
  const el = mount("ps-waveform", { peaks, duration: 40, range: [10, 20] });
  const [start, end] = el.querySelectorAll("[role=slider]");
  assert.deepEqual(
    [start.getAttribute("aria-label"), start.getAttribute("aria-valuemin"), start.getAttribute("aria-valuemax"), start.getAttribute("aria-valuenow")],
    ["Selection start", "0", "20", "10"],
  );
  assert.deepEqual([end.getAttribute("aria-valuemin"), end.getAttribute("aria-valuemax"), end.getAttribute("aria-valuetext")], ["10", "40", "0:20"]);
  assert.equal(start.getAttribute("tabindex"), "0");
});

test("arrow keys move a handle, emit the new range, and keep focus on the handle", () => {
  const el = mount("ps-waveform", { peaks, duration: 40, range: [10, 20] });
  const changes = events(el, "ps-range-change");
  let start = el.querySelector('[data-key="handle-0"]');
  start.focus();
  assert.equal(press(start, "ArrowRight").defaultPrevented, true);
  start = el.querySelector('[data-key="handle-0"]');
  assert.equal(document.activeElement, start);
  press(start, "ArrowLeft", { shiftKey: true });
  press(el.querySelector('[data-key="handle-1"]'), "End");
  assert.deepEqual(changes, [
    { start: 11, end: 20 },
    { start: 1, end: 20 },
    { start: 1, end: 40 },
  ]);
});

test("a handle cannot pass the other one, and a no-op key emits nothing", () => {
  const el = mount("ps-waveform", { peaks, duration: 40, range: [10, 11] });
  const changes = events(el, "ps-range-change");
  press(el.querySelector('[data-key="handle-0"]'), "ArrowRight", { shiftKey: true });
  press(el.querySelector('[data-key="handle-0"]'), "ArrowRight");
  assert.deepEqual(changes, [{ start: 11, end: 11 }]);
});
