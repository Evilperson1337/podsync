import { Component, define, h } from "./base.js";

// ps-artwork-card shows a publication's or episode's artwork with its title. Without artwork, or
// when the image fails to load, it shows a plain placeholder: never sample artwork.
export class ArtworkCard extends Component {
  static props = { src: "", alt: "", heading: "", subtitle: "" };

  render() {
    const placeholder = () => h("span", { class: "ps-art ps-art-placeholder", "aria-hidden": "true" }, initial(this.heading));
    const art = this.src
      ? h("img", {
          class: "ps-art",
          src: this.src,
          alt: this.alt || (this.heading ? `Artwork for ${this.heading}` : "Artwork"),
          loading: "lazy",
          onerror: (event) => swap(event.target, placeholder()),
        })
      : placeholder();
    this.paint(
      h(
        "div",
        { class: "ps-artwork-card" },
        art,
        h("span", { class: "ps-card-title" }, this.heading),
        this.subtitle && h("span", { class: "ps-card-subtitle" }, this.subtitle),
      ),
    );
  }
}

function initial(text) {
  return String(text ?? "").trim().charAt(0).toUpperCase();
}

function swap(oldNode, newNode) {
  oldNode.parentNode?.insertBefore(newNode, oldNode);
  oldNode.remove();
}

define("ps-artwork-card", ArtworkCard);
