// Shared base for the Podsync design-system components: light-DOM custom elements with no build
// step. Each component declares its properties in `static props`; setting one re-renders the
// element once it is connected. Scalar properties (string, number, boolean, or null for an
// optional number) are also read from attributes of the same name in kebab case.

const Base = globalThis.HTMLElement ?? class {};
const values = Symbol("values");

const kebab = (name) => name.replace(/[A-Z]/g, (c) => "-" + c.toLowerCase());
const isScalar = (value) => value === null || ["string", "number", "boolean"].includes(typeof value);

function fromAttribute(initial, text) {
  if (typeof initial === "boolean") return text !== null;
  if (initial === null || typeof initial === "number") return text === null || text === "" ? initial : Number(text);
  return text ?? initial;
}

export class Component extends Base {
  static props = {};

  static get observedAttributes() {
    return Object.entries(this.props)
      .filter(([, initial]) => isScalar(initial))
      .map(([name]) => kebab(name));
  }

  attributeChangedCallback(attribute, _old, text) {
    const name = Object.keys(this.constructor.props).find((key) => kebab(key) === attribute);
    if (name) this[name] = fromAttribute(this.constructor.props[name], text);
  }

  connectedCallback() {
    // A property set before the element was upgraded is an own property that hides the
    // accessor; move it behind the accessor.
    for (const name of Object.keys(this.constructor.props)) {
      if (Object.hasOwn(this, name)) {
        const value = this[name];
        delete this[name];
        this[name] = value;
      }
    }
    this.render();
  }

  update() {
    if (this.isConnected) this.render();
  }

  render() {}

  // paint replaces the element's children and keeps keyboard focus on the element with the same
  // data-key, so re-rendering under a user's cursor does not drop focus to the page.
  paint(...nodes) {
    const active = globalThis.document?.activeElement;
    const key = active && active !== this && this.contains(active) ? active.getAttribute("data-key") : null;
    this.replaceChildren(...nodes);
    if (key !== null) this.querySelector(`[data-key="${key}"]`)?.focus();
  }

  // emit dispatches a bubbling CustomEvent from this element and returns false if a listener
  // cancelled it.
  emit(type, detail = {}) {
    return this.dispatchEvent(new CustomEvent(type, { detail, bubbles: true, cancelable: true }));
  }
}

// define installs the accessors for cls.props and registers the tag when a registry exists, so
// modules load in Node without a DOM and twice in a page without throwing.
export function define(tag, cls) {
  for (const [name, initial] of Object.entries(cls.props)) {
    Object.defineProperty(cls.prototype, name, {
      configurable: true,
      get() {
        return this[values]?.has(name) ? this[values].get(name) : initial;
      },
      set(value) {
        this[values] ??= new Map();
        this[values].set(name, value);
        this.update();
      },
    });
  }
  const registry = globalThis.customElements;
  if (registry && !registry.get(tag)) registry.define(tag, cls);
  return cls;
}

// h builds an element. Attribute values of true set an empty attribute, false/null/undefined are
// skipped, "value" and "checked" are set as properties, and on<event> functions become
// listeners. Children may be nodes, strings or nested arrays of them; strings become text, never
// markup, and empty or false children are skipped so `cond && node` reads naturally.
export function h(tag, attrs = {}, ...children) {
  return build(globalThis.document.createElement(tag), attrs, children);
}

const SVG_NS = "http://www.w3.org/2000/svg";

// svg is h for SVG elements.
export function svg(tag, attrs = {}, ...children) {
  return build(globalThis.document.createElementNS(SVG_NS, tag), attrs, children);
}

function build(el, attrs, children) {
  for (const [key, value] of Object.entries(attrs)) {
    if (value === false || value === null || value === undefined) continue;
    if (key.startsWith("on") && typeof value === "function") el.addEventListener(key.slice(2), value);
    else if (key === "value" || key === "checked") el[key] = value;
    else el.setAttribute(key, value === true ? "" : String(value));
  }
  for (const child of children.flat(Infinity)) {
    if (child === null || child === undefined || child === false || child === "") continue;
    el.append(typeof child === "string" || typeof child === "number" ? String(child) : child);
  }
  return el;
}

let counter = 0;

// uid returns a document-unique id for wiring labels and ARIA references.
export function uid(prefix) {
  counter += 1;
  return `${prefix}-${counter}`;
}

// visuallyHidden is text for assistive technology only.
export function visuallyHidden(text) {
  return h("span", { class: "ps-visually-hidden" }, text);
}
