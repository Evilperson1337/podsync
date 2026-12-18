import { Component, define, h, svg } from "./base.js";
import { formatDuration } from "./format.js";

// ps-waveform draws peaks (0..1) as bars, with an optional selected range [start, end] in
// seconds. The range has two slider handles that arrow keys move (Shift for 10 s, Home/End to
// the bounds); each move emits ps-range-change. It ships no audio of its own.
export class Waveform extends Component {
  static props = { peaks: [], duration: 0, range: null, label: "Waveform" };

  render() {
    const peaks = this.peaks;
    const range = this.range;
    const width = Math.max(peaks.length, 1);
    const inRange = (i) => {
      const at = ((i + 0.5) / width) * this.duration;
      return range && at >= range[0] && at <= range[1];
    };
    const bars = peaks.map((peak, i) => {
      const height = Math.max(0.02, Math.min(1, peak)) * 100;
      return svg("rect", { x: i, y: (100 - height) / 2, width: 0.7, height, class: inRange(i) ? "is-selected" : null });
    });
    const summary = `${this.label}, ${formatDuration(this.duration)} long` + (range ? `, selected ${formatDuration(range[0])} to ${formatDuration(range[1])}` : "");
    this.paint(
      h(
        "div",
        { class: "ps-waveform" },
        svg("svg", { role: "img", "aria-label": summary, viewBox: `0 0 ${width} 100`, preserveAspectRatio: "none" }, bars),
        range && [this.handle(0, "Selection start"), this.handle(1, "Selection end")],
        range && h("p", { class: "ps-waveform-range" }, `${formatDuration(range[0])} – ${formatDuration(range[1])}`),
      ),
    );
  }

  handle(which, name) {
    const [start, end] = this.range;
    const value = this.range[which];
    const min = which === 0 ? 0 : start;
    const max = which === 0 ? end : this.duration;
    const el = h("span", {
      class: "ps-waveform-handle",
      role: "slider",
      tabindex: "0",
      "data-key": `handle-${which}`,
      "aria-label": name,
      "aria-valuemin": min,
      "aria-valuemax": max,
      "aria-valuenow": value,
      "aria-valuetext": formatDuration(value),
      onkeydown: (event) => this.key(event, which, min, max),
    });
    el.style.setProperty("left", `${this.duration > 0 ? (value / this.duration) * 100 : 0}%`);
    return el;
  }

  key(event, which, min, max) {
    const step = event.shiftKey ? 10 : 1;
    const current = this.range[which];
    const moves = { ArrowLeft: current - step, ArrowDown: current - step, ArrowRight: current + step, ArrowUp: current + step, Home: min, End: max };
    if (!Object.hasOwn(moves, event.key)) return;
    event.preventDefault();
    const range = [...this.range];
    range[which] = Math.min(max, Math.max(min, moves[event.key]));
    if (range[which] === current) return;
    this.range = range;
    this.emit("ps-range-change", { start: range[0], end: range[1] });
  }
}

define("ps-waveform", Waveform);
