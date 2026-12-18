"use strict";

// Tests the clip editor's time parsing and formatting, which decide the exact edges of a saved clip.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const vm = require("node:vm");

const window = {};
vm.runInNewContext(fs.readFileSync(__dirname + "/clipeditor.js", "utf8"), { window, document: {} });
const { parseTime, formatTime } = window.PodsyncClipEditor;

assert.equal(parseTime("83.5"), 83.5);
assert.equal(parseTime("1:23.5"), 83.5);
assert.equal(parseTime("0:00.120"), 0.12);
assert.equal(parseTime("1:02:03.25"), 3723.25);
assert.equal(parseTime(" 12 "), 12);
assert.equal(parseTime("0"), 0);
for (const bad of ["", "abc", "1:2:3:4", "-5", "1:-5", "1.2.3", "1::2", ":5", "5:", "1e3"]) {
  assert.ok(Number.isNaN(parseTime(bad)), `${JSON.stringify(bad)} must not parse`);
}

assert.equal(formatTime(0), "0:00.000");
assert.equal(formatTime(83.5), "1:23.500");
assert.equal(formatTime(0.12), "0:00.120");
assert.equal(formatTime(3723.25), "1:02:03.250");
assert.equal(formatTime(59.9996), "1:00.000", "rounding carries into the minute");
assert.equal(formatTime(-3), "0:00.000");
assert.equal(formatTime(75.4, 0), "1:15");

// Formatting then parsing returns the same time, so an edit never drifts the edge.
for (const seconds of [0, 0.001, 12.345, 59.999, 60, 3599.999, 3600, 7322.5]) {
  assert.equal(parseTime(formatTime(seconds)), seconds, `round trip of ${seconds}`);
}
console.log("clip editor tests passed");
