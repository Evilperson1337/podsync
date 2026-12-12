import { MouseEvent, reset } from "./components/testing/dom.js";
import { createRouter } from "./router.js";
import { createDrafts } from "./drafts.js";
import { ADMINISTRATOR, LISTENER } from "./routes.js";
import { test, beforeEach, afterEach } from "node:test";
import assert from "node:assert/strict";

// Every router listens on the one fake document, so each test's router is stopped after it.
const running = [];
beforeEach(reset);
afterEach(() => running.splice(0).forEach((router) => router.stop()));

// fakeBrowser models the parts of a browser window the router uses: a session history with
// pushState, back and forward (which fire popstate), a location, and full-page loads (assign).
function fakeBrowser(start = "http://admin.example.com/app/") {
  const entries = [new URL(start)];
  let index = 0;
  const popListeners = new Set();
  const loads = [];
  const location = {
    get href() {
      return entries[index].href;
    },
    get origin() {
      return entries[index].origin;
    },
    get pathname() {
      return entries[index].pathname;
    },
    get search() {
      return entries[index].search;
    },
    assign(url) {
      loads.push(url);
    },
  };
  const go = (step) => {
    index += step;
    for (const listener of [...popListeners]) listener({ type: "popstate" });
  };
  return {
    loads,
    get entries() {
      return entries.map((url) => url.pathname + url.search + url.hash);
    },
    window: {
      location,
      document: globalThis.document,
      history: {
        pushState(_state, _title, url) {
          entries.splice(index + 1, Infinity, new URL(url, location.href));
          index += 1;
        },
        replaceState(_state, _title, url) {
          entries[index] = new URL(url, location.href);
        },
        back: () => go(-1),
        forward: () => go(1),
      },
      addEventListener(type, listener) {
        if (type === "popstate") popListeners.add(listener);
      },
      removeEventListener(type, listener) {
        if (type === "popstate") popListeners.delete(listener);
      },
    },
  };
}

// recorder is a render function that keeps every state it was given and returns a view with a
// focusable heading and whatever draft the test sets for the current path.
function recorder() {
  const states = [];
  const typed = new Map();
  const render = (state) => {
    states.push(state);
    const heading = document.createElement("h1");
    heading.setAttribute("tabindex", "-1");
    document.body.replaceChildren(heading);
    return { heading, draft: () => typed.get(state.path) ?? null, unmount: () => unmounted.push(state.path) };
  };
  const unmounted = [];
  return { states, typed, unmounted, render, last: () => states.at(-1) };
}

function setup({ url, role = ADMINISTRATOR } = {}) {
  const browser = fakeBrowser(url);
  const view = recorder();
  const router = createRouter({ role, render: view.render, window: browser.window });
  router.start();
  running.push(router);
  return { browser, view, router };
}

const navigate = (href) => document.body.dispatchEvent(new CustomEvent("ps-navigate", { detail: { id: "x", href }, bubbles: true }));

function link(href, attrs = {}) {
  const a = document.createElement("a");
  a.setAttribute("href", href);
  for (const [name, value] of Object.entries(attrs)) a.setAttribute(name, value);
  a.textContent = "Open";
  document.body.append(a);
  return a;
}

const click = (el, init = {}) => {
  const event = new MouseEvent("click", { bubbles: true, cancelable: true, ...init });
  el.dispatchEvent(event);
  return event;
};

test("start draws the page in the address bar without moving focus", () => {
  const { view } = setup({ url: "http://admin.example.com/app/feeds/a%2Fb/episodes/e1?tab=notes" });
  assert.equal(view.states.length, 1);
  const state = view.last();
  assert.equal(state.status, "ok");
  assert.equal(state.route.name, "episode");
  assert.deepEqual(state.params, { feedId: "a/b", episodeId: "e1" });
  assert.equal(state.path, "/app/feeds/a%2Fb/episodes/e1?tab=notes");
  assert.equal(state.draft, null);
  assert.equal(document.activeElement, document.body);
});

test("ps-navigate adds a history entry, draws the route and focuses its heading", () => {
  const { browser, view } = setup();
  navigate("/app/feeds/abc");
  assert.deepEqual(browser.entries, ["/app/", "/app/feeds/abc"]);
  assert.equal(view.last().route.name, "feed");
  assert.deepEqual(view.last().params, { feedId: "abc" });
  assert.equal(document.activeElement, document.querySelector("h1"));
  assert.deepEqual(browser.loads, [], "no full page load");
});

test("navigating to the page already shown adds no entry", () => {
  const { browser, view } = setup({ url: "http://admin.example.com/app/publishing" });
  navigate("/app/publishing");
  assert.deepEqual(browser.entries, ["/app/publishing"]);
  assert.equal(view.states.length, 1);
});

test("a path outside the app is a full page load", () => {
  const { browser } = setup();
  navigate("/login.html");
  assert.deepEqual(browser.loads, ["http://admin.example.com/login.html"]);
  assert.deepEqual(browser.entries, ["/app/"]);
});

test("back and forward draw the route of the entry they land on", () => {
  const { browser, view } = setup();
  navigate("/app/feeds/abc");
  navigate("/app/feeds/abc/episodes/e1");
  browser.window.history.back();
  assert.equal(view.last().route.name, "feed");
  browser.window.history.back();
  assert.equal(view.last().route.name, "library");
  browser.window.history.forward();
  assert.equal(view.last().route.name, "feed");
  assert.deepEqual(view.last().params, { feedId: "abc" });
  assert.equal(document.activeElement, document.querySelector("h1"));
});

const offer = (value) => ({ eligible: true, sensitive: false, value });

test("a draft left on one page comes back with Back", () => {
  const { browser, view } = setup({ url: "http://admin.example.com/app/feeds/new" });
  view.typed.set("/app/feeds/new", offer({ url: "https://example.com/feed" }));
  navigate("/app/publishing");
  assert.equal(view.last().draft, null, "a page without a draft gets none");
  browser.window.history.back();
  assert.equal(view.last().path, "/app/feeds/new");
  assert.deepEqual(view.last().draft, { url: "https://example.com/feed" });
});

test("a draft is kept per path, and a cleared draft is forgotten", () => {
  const { browser, view } = setup({ url: "http://admin.example.com/app/feeds/a/settings" });
  view.typed.set("/app/feeds/a/settings", offer("draft for a"));
  navigate("/app/feeds/b/settings");
  assert.equal(view.last().draft, null, "feed b does not see feed a's draft");
  browser.window.history.back();
  assert.equal(view.last().draft, "draft for a");

  view.typed.delete("/app/feeds/a/settings");
  browser.window.history.forward();
  browser.window.history.back();
  assert.equal(view.last().draft, null);
});

test("a draft the policy refuses does not come back", () => {
  const { browser, view } = setup({ url: "http://admin.example.com/app/account" });
  view.typed.set("/app/account", offer({ password: "hunter2" }));
  navigate("/app/publishing");
  browser.window.history.back();
  assert.equal(view.last().draft, null, "a secret is never kept");

  view.typed.set("/app/account", { eligible: false, sensitive: false, value: { name: "Ana" } });
  navigate("/app/publishing");
  browser.window.history.back();
  assert.equal(view.last().draft, null, "an ineligible draft is never kept");
});

test("stopping keeps the current draft for the policy, as leaving would", () => {
  const drafts = createDrafts();
  drafts.signIn("ana");
  const browser = fakeBrowser("http://admin.example.com/app/feeds/a/settings");
  const view = recorder();
  const router = createRouter({ role: ADMINISTRATOR, render: view.render, drafts, window: browser.window });
  router.start();
  view.typed.set("/app/feeds/a/settings", offer({ title: "edited" }));
  router.stop();
  assert.deepEqual(drafts.get("/app/feeds/a/settings"), { title: "edited" });
});

test("an unknown app path draws the not-found view", () => {
  const { view } = setup();
  navigate("/app/nope");
  assert.equal(view.last().status, "not-found");
  assert.equal(view.last().route, null);
});

test("a route the role may not use draws the denied view", () => {
  const { view } = setup({ role: LISTENER });
  navigate("/app/feeds/abc/settings");
  assert.equal(view.last().status, "denied");
  assert.equal(view.last().route.name, "feed-settings");
  navigate("/app/feeds/abc");
  assert.equal(view.last().status, "ok");
});

test("a plain click on an app link is handled without a page load", () => {
  const { browser, view } = setup();
  const event = click(link("/app/feeds/abc"));
  assert.equal(event.defaultPrevented, true);
  assert.deepEqual(browser.entries, ["/app/", "/app/feeds/abc"]);
  assert.equal(view.last().route.name, "feed");
  click(link("http://admin.example.com/app/publishing"));
  assert.equal(view.last().route.name, "publishing", "an absolute link to this origin counts");
});

test("clicks the browser should handle are left alone", () => {
  const { browser, view } = setup({ url: "http://admin.example.com/app/account" });
  const cases = [
    ["ctrl-click", link("/app/feeds/abc"), { ctrlKey: true }],
    ["cmd-click", link("/app/feeds/abc"), { metaKey: true }],
    ["shift-click", link("/app/feeds/abc"), { shiftKey: true }],
    ["alt-click", link("/app/feeds/abc"), { altKey: true }],
    ["middle button", link("/app/feeds/abc"), { button: 1 }],
    ["new tab", link("/app/feeds/abc", { target: "_blank" }), {}],
    ["download", link("/app/feeds/abc", { download: "" }), {}],
    ["other origin", link("https://elsewhere.example/app/feeds/abc"), {}],
    ["outside the app", link("/login.html"), {}],
    ["feed file", link("/feed.xml"), {}],
    ["in-page anchor", link("#section"), {}],
  ];
  for (const [name, a, init] of cases) {
    const event = click(a, init);
    assert.equal(event.defaultPrevented, false, name);
  }
  assert.deepEqual(browser.entries, ["/app/account"]);
  assert.equal(view.states.length, 1);
  assert.deepEqual(browser.loads, []);
});

test("a click a component already handled is not handled twice", () => {
  const { browser } = setup();
  const a = link("/app/feeds/abc");
  a.addEventListener("click", (event) => event.preventDefault());
  click(a);
  assert.deepEqual(browser.entries, ["/app/"]);
});

test("a click on something inside a link counts as a click on the link", () => {
  const { view } = setup();
  const a = link("/app/publishing");
  const inner = document.createElement("span");
  a.append(inner);
  click(inner);
  assert.equal(view.last().route.name, "publishing");
});

test("stop detaches the router", () => {
  const { browser, view, router } = setup();
  router.stop();
  navigate("/app/feeds/abc");
  click(link("/app/feeds/abc"));
  assert.deepEqual(browser.entries, ["/app/"]);
  assert.equal(view.states.length, 1);
});

test("Back from an in-page anchor does not redraw the page", () => {
  const { browser, view } = setup();
  browser.window.history.pushState(null, "", "/app/#section"); // what the browser does for #section
  browser.window.history.back();
  assert.equal(view.states.length, 1);
});

test("leaving a view, or stopping, unmounts it after its draft is offered", () => {
  const { view, router } = setup();
  navigate("/app/account");
  assert.deepEqual(view.unmounted, ["/app/"]);
  router.stop();
  assert.deepEqual(view.unmounted, ["/app/", "/app/account"]);
});

test("replace keeps a view's query in the address without a new entry or a redraw", () => {
  const { browser, view, router } = setup();
  navigate("/app/feeds/new");
  navigate("/app/");
  router.replace("?q=night&source=youtube");
  assert.deepEqual(browser.entries, ["/app/", "/app/feeds/new", "/app/?q=night&source=youtube"]);
  assert.equal(view.states.length, 3, "nothing redrawn");
  assert.deepEqual(view.unmounted, ["/app/", "/app/feeds/new"], "the view stays mounted");

  // The query is part of the view's address now: Back leaves it, Forward brings it back.
  browser.window.history.back();
  assert.equal(view.last().path, "/app/feeds/new");
  browser.window.history.forward();
  assert.equal(view.last().path, "/app/?q=night&source=youtube");
  // Following a link to the same address is not a new view.
  navigate("/app/?q=night&source=youtube");
  assert.equal(view.states.length, 5);
});

// stepper is a render function whose views keep steps in the query with push, and answer
// canLeave with whatever the test puts in leave (a value, or a function returning one).
function stepper(browser, leave = { answer: true }) {
  const drawn = [];
  const updates = [];
  const render = (state) => {
    drawn.push(state.path);
    const heading = document.createElement("h1");
    heading.setAttribute("tabindex", "-1");
    document.body.replaceChildren(heading);
    return { heading, canLeave: () => (typeof leave.answer === "function" ? leave.answer() : leave.answer), update: (search) => updates.push(search) };
  };
  const router = createRouter({ role: ADMINISTRATOR, render, window: browser.window });
  router.start();
  running.push(router);
  return { router, drawn, updates };
}

const tick = () => new Promise((resolve) => setTimeout(resolve, 0));

test("push keeps a view's steps as history entries, and Back and Forward hand them to the view", () => {
  const browser = fakeBrowser("http://admin.example.com/app/feeds/new");
  const { router, drawn, updates } = stepper(browser);
  router.push("?step=metadata");
  router.push("?step=settings");
  router.push("?step=settings"); // the same address is not a new entry
  assert.deepEqual(browser.entries, ["/app/feeds/new", "/app/feeds/new?step=metadata", "/app/feeds/new?step=settings"]);
  assert.deepEqual(drawn, ["/app/feeds/new"], "pushing redraws nothing");

  browser.window.history.back();
  browser.window.history.back();
  browser.window.history.forward();
  assert.deepEqual(updates, ["?step=metadata", "", "?step=metadata"]);
  assert.deepEqual(drawn, ["/app/feeds/new"], "the view handles its own steps");
});

test("a view without update is drawn again when Back changes only its query", () => {
  const { browser, view, router } = setup({ url: "http://admin.example.com/app/feeds/new" });
  router.push("?step=metadata");
  browser.window.history.back();
  assert.deepEqual(
    view.states.map((s) => s.path),
    ["/app/feeds/new", "/app/feeds/new"],
  );
});

test("a view that refuses to be left stays, and one that agrees is left", async () => {
  const browser = fakeBrowser("http://admin.example.com/app/feeds/new");
  const leave = { answer: false };
  const { drawn } = stepper(browser, leave);
  navigate("/app/");
  assert.deepEqual(browser.entries, ["/app/feeds/new"], "no new entry");
  assert.deepEqual(drawn, ["/app/feeds/new"]);

  // The view asks the user: nothing moves until the answer.
  let answer;
  leave.answer = () => new Promise((resolve) => (answer = resolve));
  navigate("/app/");
  navigate("/app/account"); // ignored while the question is open
  assert.deepEqual(browser.entries, ["/app/feeds/new"]);
  answer(true);
  await tick();
  assert.deepEqual(browser.entries, ["/app/feeds/new", "/app/"]);
  assert.deepEqual(drawn, ["/app/feeds/new", "/app/"]);
});

test("a full load off the app also asks first", async () => {
  const browser = fakeBrowser("http://admin.example.com/app/feeds/new");
  const leave = { answer: false };
  stepper(browser, leave);
  navigate("/ui/");
  assert.deepEqual(browser.loads, []);
  leave.answer = true;
  navigate("/ui/");
  assert.deepEqual(browser.loads, ["http://admin.example.com/ui/"]);
});

test("Back to another page asks first; staying puts the view's address back", async () => {
  const browser = fakeBrowser("http://admin.example.com/app/");
  const leave = { answer: true };
  const { router, drawn } = stepper(browser, leave);
  navigate("/app/feeds/new");
  router.push("?step=metadata");

  let answer;
  leave.answer = () => new Promise((resolve) => (answer = resolve));
  browser.window.history.back(); // within the view: no question
  assert.equal(answer, undefined);
  browser.window.history.back(); // to the Library
  answer(false);
  await tick();
  assert.deepEqual(browser.entries, ["/app/", "/app/feeds/new"], "the view's address is back, as a new entry");
  assert.deepEqual(drawn, ["/app/", "/app/feeds/new"], "nothing redrawn");

  browser.window.history.back();
  answer(true);
  await tick();
  assert.deepEqual(drawn, ["/app/", "/app/feeds/new", "/app/"]);
  assert.equal(document.activeElement, document.querySelector("h1"));
});

test("stopping never asks, so an ended session keeps the draft without a question", () => {
  const browser = fakeBrowser("http://admin.example.com/app/feeds/new");
  let asked = 0;
  const { router } = stepper(browser, {
    answer: () => {
      asked += 1;
      return false;
    },
  });
  router.stop();
  running.splice(running.indexOf(router), 1);
  assert.equal(asked, 0);
});
