import { events, mount, press, reset } from "./dom.js";
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);

test("selectors match tag, id, class, attributes and descendants", () => {
  const root = document.createElement("div");
  const list = document.createElement("ul");
  list.className = "menu wide";
  const item = document.createElement("li");
  item.id = "first";
  item.setAttribute("data-state", "on");
  item.setAttribute("aria-current", "page");
  list.append(item, document.createElement("li"));
  root.append(list);
  document.body.append(root);

  assert.equal(root.querySelectorAll("li").length, 2);
  assert.equal(root.querySelector("#first"), item);
  assert.equal(root.querySelector(".menu.wide li"), item);
  assert.equal(root.querySelector('[data-state="on"]'), item);
  assert.equal(root.querySelector("[aria-current=page]"), item);
  assert.equal(root.querySelectorAll("ul [aria-current], #missing").length, 1);
  assert.equal(root.querySelector("ol li"), null);
  assert.equal(item.closest(".menu"), list);
  item.setAttribute("aria-label", "Remove rule 1");
  assert.equal(root.querySelector('ul [aria-label="Remove rule 1"]'), item);
  assert.throws(() => root.querySelector("ul > li"), /unsupported selector/);
  assert.throws(() => root.append([item]), /cannot insert/);
});

test("events bubble, stop, and report cancellation", () => {
  const outer = document.createElement("div");
  const inner = document.createElement("button");
  outer.append(inner);
  document.body.append(outer);
  const seen = [];
  outer.addEventListener("ping", (event) => seen.push([event.currentTarget, event.target]));
  document.addEventListener("ping", () => seen.push("document"));

  inner.dispatchEvent(new CustomEvent("ping", { bubbles: true }));
  assert.deepEqual(seen, [[outer, inner], "document"]);

  seen.length = 0;
  inner.addEventListener("ping", (event) => event.stopPropagation());
  inner.dispatchEvent(new CustomEvent("ping", { bubbles: true }));
  assert.deepEqual(seen, []);

  outer.addEventListener("go", (event) => event.preventDefault());
  assert.equal(inner.dispatchEvent(new Event("go", { bubbles: true, cancelable: true })), false);
});

test("text, attributes, classList and dataset read back what was written", () => {
  const el = document.createElement("p");
  el.append("one ", document.createElement("b"));
  el.children[0].textContent = "two";
  assert.equal(el.textContent, "one two");
  el.classList.add("a", "b");
  el.classList.toggle("a");
  assert.equal(el.className, "b");
  el.dataset.episodeId = "42";
  assert.equal(el.getAttribute("data-episode-id"), "42");
  el.hidden = true;
  assert.equal(el.hasAttribute("hidden"), true);
  el.toggleAttribute("hidden");
  assert.equal(el.hidden, false);
  el.textContent = "<b>not markup</b>";
  assert.equal(el.children.length, 0);
});

test("custom elements are built by createElement and told when they connect", () => {
  const log = [];
  class Probe extends HTMLElement {
    static observedAttributes = ["mode"];
    connectedCallback() {
      log.push("connected");
    }
    disconnectedCallback() {
      log.push("disconnected");
    }
    attributeChangedCallback(name, old, value) {
      log.push(`${name}:${old}->${value}`);
    }
  }
  customElements.define("test-probe", Probe);
  const el = document.createElement("test-probe");
  assert.ok(el instanceof Probe);
  assert.equal(el.localName, "test-probe");
  el.setAttribute("mode", "a");
  el.setAttribute("other", "x");
  const wrapper = document.createElement("div");
  wrapper.append(el);
  document.body.append(wrapper);
  wrapper.remove();
  assert.deepEqual(log, ["mode:null->a", "connected", "disconnected"]);
});

test("a submit button click submits its form; a type=button click does not", () => {
  const form = document.createElement("form");
  const submit = document.createElement("button");
  const plain = document.createElement("button");
  plain.setAttribute("type", "button");
  form.append(submit, plain);
  document.body.append(form);
  const submits = events(form, "submit");
  plain.click();
  assert.equal(submits.length, 0);
  submit.click();
  assert.equal(submits.length, 1);
});

test("dialog stand-in opens modally, closes with a value, and cancels on Escape", () => {
  const dialog = document.createElement("dialog");
  const button = document.createElement("button");
  dialog.append(button);
  document.body.append(dialog);
  const closes = events(dialog, "close");
  dialog.showModal();
  assert.equal(dialog.open, true);
  dialog.close("yes");
  assert.equal(dialog.returnValue, "yes");
  assert.equal(closes.length, 1);

  dialog.returnValue = "";
  dialog.showModal();
  press(button, "Escape");
  assert.equal(dialog.open, false);
  assert.equal(dialog.returnValue, "");
  assert.equal(closes.length, 2);
});

test("focus is tracked as document.activeElement and reset clears the page", () => {
  const el = mount("button");
  el.focus();
  assert.equal(document.activeElement, el);
  reset();
  assert.equal(document.activeElement, document.body);
  assert.equal(document.body.children.length, 0);
});

test("audio stand-in plays only with a source, pauses, and aborts on load", async () => {
  const audio = document.createElement("audio");
  const seen = [];
  for (const type of ["play", "pause", "emptied"]) audio.addEventListener(type, () => seen.push(type));
  assert.equal(audio.paused, true);
  assert.ok(Number.isNaN(audio.duration));
  await assert.rejects(audio.play(), { name: "NotSupportedError" });

  audio.src = "/media/1";
  assert.equal(audio.getAttribute("src"), "/media/1");
  await audio.play();
  assert.equal(audio.paused, false);
  audio.currentTime = 30;
  audio.duration = 60;
  audio.pause();
  audio.pause();
  assert.equal(audio.paused, true);

  audio.removeAttribute("src");
  audio.load();
  assert.equal(audio.src, "");
  assert.equal(audio.currentTime, 0);
  assert.ok(Number.isNaN(audio.duration));
  assert.equal(audio.loads, 1);
  assert.deepEqual(seen, ["play", "pause", "emptied"]);
});
