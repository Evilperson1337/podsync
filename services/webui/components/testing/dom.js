// A minimal fake DOM for component tests. Importing this module installs document, HTMLElement,
// Event, CustomEvent, KeyboardEvent and customElements on globalThis. It covers only what the
// components use; anything else should fail loudly rather than pretend to work.

const SVG_NS = "http://www.w3.org/2000/svg";

export class Event {
  constructor(type, init = {}) {
    this.type = type;
    this.bubbles = Boolean(init.bubbles);
    this.cancelable = Boolean(init.cancelable);
    this.defaultPrevented = false;
    this.target = null;
    this.currentTarget = null;
    this.stopped = false;
  }
  preventDefault() {
    if (this.cancelable) this.defaultPrevented = true;
  }
  stopPropagation() {
    this.stopped = true;
  }
}

export class CustomEvent extends Event {
  constructor(type, init = {}) {
    super(type, init);
    this.detail = init.detail ?? null;
  }
}

export class KeyboardEvent extends Event {
  constructor(type, init = {}) {
    super(type, init);
    this.key = init.key ?? "";
    this.shiftKey = Boolean(init.shiftKey);
    this.ctrlKey = Boolean(init.ctrlKey);
    this.metaKey = Boolean(init.metaKey);
    this.altKey = Boolean(init.altKey);
  }
}

export class MouseEvent extends Event {
  constructor(type, init = {}) {
    super(type, init);
    this.button = init.button ?? 0;
    this.ctrlKey = Boolean(init.ctrlKey);
    this.metaKey = Boolean(init.metaKey);
    this.shiftKey = Boolean(init.shiftKey);
    this.altKey = Boolean(init.altKey);
  }
}

class Node {
  constructor() {
    this.parentNode = null;
    this.childNodes = [];
    this.listeners = new Map();
  }

  get parentElement() {
    return this.parentNode instanceof Element ? this.parentNode : null;
  }

  get isConnected() {
    let node = this;
    while (node.parentNode) node = node.parentNode;
    return node === globalThis.document;
  }

  get textContent() {
    return this.childNodes.map((child) => child.textContent).join("");
  }

  set textContent(value) {
    this.replaceChildren(String(value ?? ""));
  }

  get children() {
    return this.childNodes.filter((child) => child instanceof Element);
  }

  get firstElementChild() {
    return this.children[0] ?? null;
  }

  append(...nodes) {
    for (const node of nodes) this.insertBefore(node, null);
  }

  prepend(...nodes) {
    const first = this.childNodes[0] ?? null;
    for (const node of nodes) this.insertBefore(node, first);
  }

  appendChild(node) {
    return this.insertBefore(node, null);
  }

  insertBefore(node, ref) {
    // A browser would quietly insert the text "[object ...]"; fail instead.
    if (typeof node !== "string" && !(node instanceof Node)) throw new TypeError(`fake DOM: cannot insert ${node}`);
    const child = typeof node === "string" ? new Text(node) : node;
    if (child.parentNode) child.parentNode.removeChild(child);
    const index = ref ? this.childNodes.indexOf(ref) : -1;
    if (index === -1) this.childNodes.push(child);
    else this.childNodes.splice(index, 0, child);
    child.parentNode = this;
    if (this.isConnected) walk(child, (n) => n.connectedCallback?.());
    return child;
  }

  removeChild(child) {
    const index = this.childNodes.indexOf(child);
    if (index === -1) throw new Error("removeChild: not a child");
    const wasConnected = child.isConnected;
    this.childNodes.splice(index, 1);
    child.parentNode = null;
    if (wasConnected) walk(child, (n) => n.disconnectedCallback?.());
    return child;
  }

  replaceChildren(...nodes) {
    for (const child of [...this.childNodes]) this.removeChild(child);
    this.append(...nodes);
  }

  remove() {
    this.parentNode?.removeChild(this);
  }

  contains(other) {
    for (let node = other; node; node = node.parentNode) if (node === this) return true;
    return false;
  }

  addEventListener(type, listener) {
    if (!this.listeners.has(type)) this.listeners.set(type, new Set());
    this.listeners.get(type).add(listener);
  }

  removeEventListener(type, listener) {
    this.listeners.get(type)?.delete(listener);
  }

  dispatchEvent(event) {
    event.target = this;
    const path = [];
    for (let node = this; node; node = node.parentNode) path.push(node);
    for (const node of event.bubbles ? path : [this]) {
      event.currentTarget = node;
      for (const listener of [...(node.listeners.get(event.type) ?? [])]) {
        if (typeof listener === "function") listener.call(node, event);
        else listener.handleEvent(event);
      }
      if (event.stopped) break;
    }
    event.currentTarget = null;
    if (!event.defaultPrevented) this.activate?.(event);
    return !event.defaultPrevented;
  }

  querySelectorAll(selector) {
    const groups = parseSelectorList(selector);
    const found = [];
    walk(this, (node) => {
      if (node !== this && node instanceof Element && groups.some((g) => matchesChain(node, g))) {
        found.push(node);
      }
    });
    return found;
  }

  querySelector(selector) {
    return this.querySelectorAll(selector)[0] ?? null;
  }
}

class Text extends Node {
  constructor(data) {
    super();
    this.data = String(data);
  }
  get textContent() {
    return this.data;
  }
  set textContent(value) {
    this.data = String(value ?? "");
  }
}

function walk(node, visit) {
  visit(node);
  for (const child of [...node.childNodes]) walk(child, visit);
}

const BOOLEAN_PROPS = ["hidden", "disabled", "open"];
const FORM_CONTROLS = ["input", "select", "textarea", "button"];

export class Element extends Node {
  constructor(tagName, namespaceURI = null) {
    super();
    this.localName = tagName.toLowerCase();
    this.namespaceURI = namespaceURI;
    this.attributes = new Map();
    this.style = new Style();
    if (FORM_CONTROLS.includes(this.localName)) {
      this.value = "";
      this.checked = false;
    }
  }

  get tagName() {
    return this.namespaceURI === SVG_NS ? this.localName : this.localName.toUpperCase();
  }

  getAttribute(name) {
    return this.attributes.has(name) ? this.attributes.get(name) : null;
  }

  setAttribute(name, value) {
    const old = this.getAttribute(name);
    this.attributes.set(name, String(value));
    this.attributeChanged(name, old, String(value));
  }

  hasAttribute(name) {
    return this.attributes.has(name);
  }

  removeAttribute(name) {
    if (!this.attributes.has(name)) return;
    const old = this.getAttribute(name);
    this.attributes.delete(name);
    this.attributeChanged(name, old, null);
  }

  toggleAttribute(name, force) {
    const on = force ?? !this.hasAttribute(name);
    if (on) {
      if (!this.hasAttribute(name)) this.setAttribute(name, "");
    } else {
      this.removeAttribute(name);
    }
    return on;
  }

  attributeChanged(name, old, value) {
    if (this.constructor.observedAttributes?.includes(name)) {
      this.attributeChangedCallback?.(name, old, value);
    }
  }

  get id() {
    return this.getAttribute("id") ?? "";
  }
  set id(value) {
    this.setAttribute("id", value);
  }

  get className() {
    return this.getAttribute("class") ?? "";
  }
  set className(value) {
    this.setAttribute("class", value);
  }

  get classList() {
    const el = this;
    const read = () => el.className.split(/\s+/).filter(Boolean);
    const write = (list) => el.setAttribute("class", [...new Set(list)].join(" "));
    return {
      contains: (name) => read().includes(name),
      add: (...names) => write([...read(), ...names]),
      remove: (...names) => write(read().filter((n) => !names.includes(n))),
      toggle(name, force) {
        const on = force ?? !read().includes(name);
        if (on) this.add(name);
        else this.remove(name);
        return on;
      },
    };
  }

  get dataset() {
    const el = this;
    const attr = (key) => "data-" + key.replace(/[A-Z]/g, (c) => "-" + c.toLowerCase());
    return new Proxy(
      {},
      {
        get: (_, key) => el.getAttribute(attr(String(key))) ?? undefined,
        set: (_, key, value) => {
          el.setAttribute(attr(String(key)), value);
          return true;
        },
        deleteProperty: (_, key) => {
          el.removeAttribute(attr(String(key)));
          return true;
        },
      },
    );
  }

  focus() {
    globalThis.document.activeElement = this;
  }

  blur() {
    if (globalThis.document.activeElement === this) globalThis.document.activeElement = globalThis.document.body;
  }

  click() {
    this.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true }));
  }

  // Default actions that run after an uncancelled event, as a browser would.
  activate(event) {
    if (event.type !== "click") return;
    const submitter = this.closest("button");
    if (submitter && (submitter.getAttribute("type") ?? "submit") === "submit") {
      submitter.closest("form")?.requestSubmit();
    }
  }

  matches(selector) {
    return parseSelectorList(selector).some((g) => matchesChain(this, g));
  }

  closest(selector) {
    for (let node = this; node instanceof Element; node = node.parentNode) {
      if (node.matches(selector)) return node;
    }
    return null;
  }
}

for (const prop of BOOLEAN_PROPS) {
  Object.defineProperty(Element.prototype, prop, {
    get() {
      return this.hasAttribute(prop);
    },
    set(on) {
      this.toggleAttribute(prop, Boolean(on));
    },
  });
}

class Style {
  constructor() {
    this.props = new Map();
  }
  setProperty(name, value) {
    this.props.set(name, String(value));
  }
  getPropertyValue(name) {
    return this.props.get(name) ?? "";
  }
}

// An option's value reflects its value attribute, falling back to its text.
class HTMLOptionElement extends Element {
  get value() {
    return this.getAttribute("value") ?? this.textContent;
  }
  set value(text) {
    this.setAttribute("value", text);
  }
}

class HTMLFormElement extends Element {
  requestSubmit() {
    this.dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
  }
}

// A stand-in for <dialog>: showModal and close set the open attribute and returnValue, Escape
// fires a cancellable "cancel" and then closes, and close fires "close".
class HTMLDialogElement extends Element {
  constructor(tagName) {
    super(tagName);
    this.returnValue = "";
    this.addEventListener("keydown", (event) => {
      if (event.key !== "Escape" || !this.open) return;
      if (this.dispatchEvent(new Event("cancel", { cancelable: true }))) this.close();
    });
  }
  showModal() {
    if (this.open) throw new Error("InvalidStateError: dialog is already open");
    this.open = true;
  }
  close(returnValue) {
    if (!this.open) return;
    if (returnValue !== undefined) this.returnValue = String(returnValue);
    this.open = false;
    this.dispatchEvent(new Event("close"));
  }
}

// A stand-in for <audio> that never fetches anything. src reflects the attribute. play() fails
// with no source, as a browser's does; otherwise it unpauses and fires "play". load() aborts:
// paused, back to the start, no duration, and "emptied". A test plays the media's part by setting
// duration and currentTime and dispatching the events a browser would ("durationchange",
// "timeupdate", "ended", "error"). loads counts the calls to load().
class HTMLAudioElement extends Element {
  constructor(tagName) {
    super(tagName);
    this.paused = true;
    this.currentTime = 0;
    this.duration = NaN;
    this.loads = 0;
  }
  get src() {
    return this.getAttribute("src") ?? "";
  }
  set src(value) {
    this.setAttribute("src", value);
  }
  play() {
    if (!this.src) return Promise.reject(Object.assign(new Error("no supported source"), { name: "NotSupportedError" }));
    if (this.paused) {
      this.paused = false;
      this.dispatchEvent(new Event("play"));
    }
    return Promise.resolve();
  }
  pause() {
    if (this.paused) return;
    this.paused = true;
    this.dispatchEvent(new Event("pause"));
  }
  load() {
    this.loads += 1;
    this.paused = true;
    this.currentTime = 0;
    this.duration = NaN;
    this.dispatchEvent(new Event("emptied"));
  }
}

const ELEMENT_CLASSES = { form: HTMLFormElement, dialog: HTMLDialogElement, option: HTMLOptionElement, audio: HTMLAudioElement };

// Custom elements in this fake are constructed by document.createElement only, so the
// constructor finds its tag from the registry.
let constructing = null;

export class HTMLElement extends Element {
  constructor() {
    super(constructing ?? globalThis.customElements.tagFor(new.target) ?? "unknown");
  }
}

class CustomElementRegistry {
  constructor() {
    this.byName = new Map();
  }
  define(name, cls) {
    if (this.byName.has(name)) throw new Error(`NotSupportedError: ${name} is already defined`);
    this.byName.set(name, cls);
  }
  get(name) {
    return this.byName.get(name);
  }
  tagFor(cls) {
    for (const [name, c] of this.byName) if (c === cls) return name;
    return null;
  }
}

class Document extends Node {
  constructor() {
    super();
    this.documentElement = new Element("html");
    this.body = new Element("body");
    this.documentElement.parentNode = this;
    this.childNodes = [this.documentElement];
    this.documentElement.childNodes = [this.body];
    this.body.parentNode = this.documentElement;
    this.activeElement = this.body;
  }
  createElement(tagName) {
    const name = tagName.toLowerCase();
    const custom = globalThis.customElements.get(name);
    if (custom) {
      constructing = name;
      try {
        return new custom();
      } finally {
        constructing = null;
      }
    }
    const cls = ELEMENT_CLASSES[name] ?? Element;
    return new cls(name);
  }
  createElementNS(namespaceURI, tagName) {
    return new Element(tagName, namespaceURI);
  }
  createTextNode(data) {
    return new Text(data);
  }
}

// --- Selectors: compound selectors of tag, #id, .class, [attr] and [attr=value], joined by
// descendant combinators, in a comma-separated list.

function parseSelectorList(selector) {
  return splitOutsideBrackets(selector, ",").map((part) => splitOutsideBrackets(part.trim(), " ").map(parseCompound));
}

// splitOutsideBrackets splits on sep except inside [...], so attribute values may hold spaces.
function splitOutsideBrackets(text, sep) {
  const parts = [""];
  let depth = 0;
  for (const c of text) {
    if (c === "[") depth += 1;
    if (c === "]") depth -= 1;
    if (c === sep && depth === 0) parts.push("");
    else parts[parts.length - 1] += c;
  }
  return parts.filter((part) => part.trim() !== "");
}

function parseCompound(text) {
  const out = { tag: null, id: null, classes: [], attrs: [] };
  const re = /^([a-zA-Z][\w-]*|\*)|#([\w-]+)|\.([\w-]+)|\[([\w-]+)(?:=(?:"([^"]*)"|'([^']*)'|([^\]]*)))?\]/g;
  let consumed = 0;
  for (const m of text.matchAll(re)) {
    if (m.index !== consumed) break;
    consumed += m[0].length;
    if (m[1] && m[1] !== "*") out.tag = m[1].toLowerCase();
    else if (m[2]) out.id = m[2];
    else if (m[3]) out.classes.push(m[3]);
    else if (m[4]) out.attrs.push({ name: m[4], value: m[5] ?? m[6] ?? m[7] ?? null });
  }
  if (consumed !== text.length) throw new Error(`fake DOM: unsupported selector "${text}"`);
  return out;
}

function matchesCompound(el, c) {
  if (c.tag && el.localName !== c.tag) return false;
  if (c.id && el.id !== c.id) return false;
  if (c.classes.some((name) => !el.classList.contains(name))) return false;
  return c.attrs.every((a) => (a.value === null ? el.hasAttribute(a.name) : el.getAttribute(a.name) === a.value));
}

// The last compound must match el; each earlier one must match some ancestor, as in a browser,
// where the whole document is searched and only the results are scoped.
function matchesChain(el, chain) {
  if (!matchesCompound(el, chain[chain.length - 1])) return false;
  let node = el.parentNode;
  for (let i = chain.length - 2; i >= 0; i--) {
    while (node instanceof Element && !matchesCompound(node, chain[i])) node = node.parentNode;
    if (!(node instanceof Element)) return false;
    node = node.parentNode;
  }
  return true;
}

// --- Test helpers.

// mount creates a custom element, assigns its properties, and attaches it to the document.
export function mount(tag, props = {}) {
  const el = globalThis.document.createElement(tag);
  Object.assign(el, props);
  globalThis.document.body.append(el);
  return el;
}

// reset empties the document and the clipboard between tests.
export function reset() {
  globalThis.document.body.replaceChildren();
  globalThis.document.activeElement = globalThis.document.body;
  clipboard.text = null;
}

// events records the detail of every event of type that reaches el.
export function events(el, type) {
  const seen = [];
  el.addEventListener(type, (event) => seen.push(event.detail));
  return seen;
}

// press dispatches a bubbling, cancellable keydown on el and returns the event.
export function press(el, key, init = {}) {
  const event = new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true, ...init });
  el.dispatchEvent(event);
  return event;
}

// change sets a form control's value and fires the events a user edit would.
export function change(el, value) {
  if (typeof value === "boolean") el.checked = value;
  else el.value = value;
  el.dispatchEvent(new Event("input", { bubbles: true }));
  el.dispatchEvent(new Event("change", { bubbles: true }));
}

export const clipboard = {
  text: null,
  async writeText(text) {
    clipboard.text = String(text);
  },
};

Object.assign(globalThis, {
  Event,
  CustomEvent,
  KeyboardEvent,
  MouseEvent,
  HTMLElement,
  customElements: new CustomElementRegistry(),
});
globalThis.document = new Document();
Object.defineProperty(globalThis.navigator, "clipboard", { value: clipboard, configurable: true });
