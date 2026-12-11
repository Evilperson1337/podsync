import { Component, define, h } from "./base.js";

// ps-app-shell lays out the page regions once and exposes them for the router to fill: topBar,
// contextBar, notices (banners, toasts and operations from the shared states), sidebar, stage (the
// main landmark) and player, plus announcer, the one polite live region for announcements. It
// never re-renders the regions, so their contents and the playing audio survive navigation.
export class AppShell extends Component {
  static props = { brand: "Podsync" };

  #regions = null;

  get topBar() {
    return this.#build().topBar;
  }
  get contextBar() {
    return this.#build().contextBar;
  }
  get notices() {
    return this.#build().notices;
  }
  get announcer() {
    return this.#build().announcer;
  }
  get sidebar() {
    return this.#build().sidebar;
  }
  get stage() {
    return this.#build().stage;
  }
  get player() {
    return this.#build().player;
  }

  render() {
    this.#build();
    this.querySelector(".ps-brand").textContent = this.brand;
  }

  #build() {
    if (this.#regions) return this.#regions;
    const stage = h("main", { id: "ps-main", class: "ps-stage", tabindex: "-1" });
    this.#regions = {
      topBar: h("div", { class: "ps-top-slot" }),
      contextBar: h("div", { class: "ps-context" }),
      notices: h("div", { class: "ps-notices" }),
      // Present and empty from the start, so a screen reader is already watching it when text
      // arrives.
      announcer: h("div", { class: "ps-visually-hidden", role: "status", "aria-live": "polite", "aria-atomic": "true" }),
      sidebar: h("div", { class: "ps-sidebar" }),
      stage,
      player: h("section", { class: "ps-player", "aria-label": "Player" }),
    };
    const skip = h(
      "a",
      {
        class: "ps-skip-link",
        href: "#ps-main",
        onclick: (event) => {
          event.preventDefault();
          stage.focus();
        },
      },
      "Skip to content",
    );
    this.replaceChildren(
      skip,
      h("header", { class: "ps-top" }, h("span", { class: "ps-brand" }, this.brand), this.#regions.topBar),
      this.#regions.contextBar,
      this.#regions.notices,
      h("div", { class: "ps-workspace" }, this.#regions.sidebar, stage),
      this.#regions.player,
      this.#regions.announcer,
    );
    return this.#regions;
  }
}

define("ps-app-shell", AppShell);
