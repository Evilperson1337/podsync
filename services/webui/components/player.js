import { Component, define, h } from "./base.js";
import { formatDuration } from "./format.js";

const ARROW_STEPS = { ArrowRight: 5, ArrowUp: 5, ArrowLeft: -5, ArrowDown: -5 };

// ps-player plays one episode with compact native controls around one <audio> element, built once
// and kept for the element's life, so changing the episode or the page never interrupts it.
// playback.js decides what plays; the player only shows it. It is hidden while nothing is loaded.
export class Player extends Component {
  static props = { title: "", subtitle: "", src: "" };

  #parts = null;
  #start = 0; // where to start once the media's length is known

  // The region the controller fills with a failure (state-view.js).
  get problem() {
    return this.#build().problem;
  }

  get position() {
    return this.#build().audio.currentTime;
  }
  set position(seconds) {
    this.#build().audio.currentTime = seconds;
    this.#paint();
  }

  // load shows an episode and starts loading it, at `at` seconds. Loading the same address again
  // starts over, which is how a failed episode is retried.
  load({ title, subtitle = "", src, at = 0 }) {
    const { audio, problem } = this.#build();
    problem.replaceChildren();
    this.#start = at;
    this.title = title;
    this.subtitle = subtitle;
    if (this.src === src) audio.load();
    else this.src = src;
  }

  play() {
    // A refused or interrupted play leaves the player paused, and the button says so.
    return this.#build()
      .audio.play()
      .catch(() => {});
  }

  pause() {
    this.#build().audio.pause();
  }

  // clear stops playback, aborts the download and forgets the episode, leaving no title, subtitle
  // or address in the page.
  clear() {
    const { audio, problem } = this.#build();
    audio.pause();
    problem.replaceChildren();
    this.#start = 0;
    this.title = "";
    this.subtitle = "";
    this.src = "";
  }

  render() {
    const { audio, title, subtitle } = this.#build();
    title.textContent = this.title;
    subtitle.textContent = this.subtitle;
    if ((audio.getAttribute("src") ?? "") !== this.src) {
      if (this.src) audio.setAttribute("src", this.src);
      else audio.removeAttribute("src");
      // Without a source, load() is what stops a download already under way.
      audio.load();
    }
    this.hidden = !this.src;
    this.#paint();
  }

  #paint() {
    const { audio, toggle, seek, time } = this.#build();
    toggle.textContent = audio.paused ? "Play" : "Pause";
    const known = Number.isFinite(audio.duration) && audio.duration > 0;
    const elapsed = formatDuration(Math.min(audio.currentTime, known ? audio.duration : Infinity));
    const total = known ? formatDuration(audio.duration) : null;
    seek.setAttribute("max", String(known ? Math.floor(audio.duration) : 0));
    seek.value = String(Math.floor(audio.currentTime));
    seek.disabled = !known;
    seek.setAttribute("aria-valuetext", total ? `${elapsed} of ${total}` : elapsed);
    time.textContent = total ? `${elapsed} / ${total}` : elapsed;
  }

  #state(type) {
    this.#paint();
    this.emit("ps-player-state", { playing: !this.#parts.audio.paused, ended: type === "ended", error: type === "error" });
  }

  #build() {
    if (this.#parts) return this.#parts;
    const audio = h("audio", {
      onloadedmetadata: () => {
        if (this.#start > 0) audio.currentTime = this.#start;
        this.#start = 0;
        this.#paint();
      },
      ondurationchange: () => this.#paint(),
      ontimeupdate: () => this.#paint(),
      onplay: () => this.#state("play"),
      onpause: () => this.#state("pause"),
      onended: () => this.#state("ended"),
      onemptied: () => this.#state("emptied"),
      onerror: () => this.#state("error"),
    });
    const toggle = h("button", { type: "button", class: "ps-player-toggle", onclick: () => (audio.paused ? this.play() : this.pause()) });
    const seek = h("input", {
      type: "range",
      class: "ps-player-seek",
      "aria-label": "Seek",
      min: "0",
      step: "1",
      oninput: () => (this.position = Number(seek.value)),
      // The arrow keys skip a few seconds from where playback is, not from the slider's whole second.
      onkeydown: (event) => {
        const step = ARROW_STEPS[event.key];
        if (step === undefined || seek.disabled) return;
        event.preventDefault();
        this.position = Math.min(Math.max(0, audio.currentTime + step), audio.duration);
      },
    });
    const title = h("span", { class: "ps-player-title" });
    const subtitle = h("span", { class: "ps-player-subtitle" });
    const time = h("span", { class: "ps-player-time", "aria-hidden": "true" });
    const close = h("button", { type: "button", class: "ps-player-close", "aria-label": "Close player" }, "Close");
    close.addEventListener("click", () => {
      this.clear();
      this.emit("ps-close");
    });
    const problem = h("div", { class: "ps-player-problem" });
    this.#parts = { audio, toggle, seek, title, subtitle, time, problem };
    this.replaceChildren(
      audio,
      h("div", { class: "ps-player-bar" }, toggle, h("div", { class: "ps-player-info" }, title, subtitle), seek, time, close),
      problem,
    );
    return this.#parts;
  }
}

define("ps-player", Player);
