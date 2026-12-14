import { ROUTES, ADMINISTRATOR, LISTENER, allowed, firstPath, href, match, navFor, resolve, section } from "./routes.js";
import { test } from "node:test";
import assert from "node:assert/strict";

const named = (path) => match(path)?.route.name ?? null;

test("paths match their workspace and decode their params", () => {
  assert.deepEqual(match("/app/"), { route: ROUTES.find((r) => r.name === "library"), params: {} });
  assert.equal(named("/app/publishing"), "publishing");
  assert.equal(named("/app/account"), "account");
  assert.equal(named("/app/metadata-review"), "metadata-review");
  assert.deepEqual(match("/app/metadata-review/abc/episodes/ep%201").params, { feedId: "abc", episodeId: "ep 1" });
  assert.deepEqual(match("/app/feeds/abc").params, { feedId: "abc" });
  assert.deepEqual(match("/app/feeds/abc/settings").params, { feedId: "abc" });
  assert.deepEqual(match("/app/feeds/a%2Fb/episodes/e%201").params, { feedId: "a/b", episodeId: "e 1" });
  assert.equal(named("/app/feeds/abc/episodes/e1"), "episode");
});

test("a literal segment beats a param", () => {
  assert.equal(named("/app/feeds/new"), "add-feed");
  assert.equal(named("/app/feeds/new/settings"), "feed-settings", "a feed may still be called new below its own path");
  assert.equal(named("/app/feeds/%6Eew"), "feed", "an encoded id is an id, not the literal");
});

test("unknown and malformed paths match nothing", () => {
  for (const path of ["/app/nope", "/app/feeds", "/app/feeds/abc/episodes", "/app/feeds/%E0%A4%A", "/feeds/abc", "/"]) {
    assert.equal(match(path), null, path);
  }
});

test("href and match round-trip awkward ids on every route", () => {
  const ids = ["plain", "with space", "a/b", "100%", "news.daily", "?q=1#x", "ünïcødé 🎧", "new", "settings", "episodes"];
  for (const route of ROUTES) {
    const names = [...route.pattern.matchAll(/:([A-Za-z]+)/g)].map(([, name]) => name);
    for (const id of ids) {
      const params = Object.fromEntries(names.map((name) => [name, id]));
      const path = href(route.name, params);
      assert.deepEqual(match(path), { route, params }, path);
    }
  }
});

test("href encodes every param so no id looks like a file", () => {
  assert.equal(href("library"), "/app/");
  assert.equal(href("feed", { feedId: "news.daily" }), "/app/feeds/news%2Edaily");
  assert.equal(href("feed-settings", { feedId: "a b" }), "/app/feeds/a%20b/settings");
  assert.equal(href("feed", { feedId: "new" }), "/app/feeds/%6Eew");
  assert.throws(() => href("feed", {}), /missing feedId/);
  assert.throws(() => href("feed", { feedId: "" }), /missing feedId/);
  assert.throws(() => href("nope"), /no route named nope/);
});

test("a listener never gets an administrator route in the navigation", () => {
  const items = navFor(LISTENER);
  assert.deepEqual(
    items.map((item) => item.id),
    ["library", "account"],
  );
  for (const item of items) assert.ok(allowed(match(item.href).route, LISTENER), item.id);
  for (const route of ROUTES.filter((r) => !r.roles.includes(LISTENER))) {
    assert.ok(!items.some((item) => item.id === route.name), route.name);
  }
});

test("an administrator gets every section, grouped", () => {
  assert.deepEqual(navFor(ADMINISTRATOR), [
    { id: "library", label: "Library", href: "/app/", group: "Listen" },
    { id: "add-feed", label: "Add feed", href: "/app/feeds/new", group: "Manage" },
    { id: "publishing", label: "Publishing Studio", href: "/app/publishing", group: "Manage" },
    { id: "metadata-review", label: "Metadata Review", href: "/app/metadata-review", group: "Manage" },
    { id: "ledger", label: "Episode Ledger", href: "/app/ledger", group: "Manage" },
    { id: "media-archive", label: "Media Archive", href: "/app/media-archive", group: "Manage" },
    { id: "publication-inspector", label: "Publication Inspector", href: "/app/publication-inspector", group: "Manage" },
    { id: "signal-desk", label: "Signal Desk", href: "/app/signals", group: "Manage" },
    { id: "sunset-desk", label: "Sunset Desk", href: "/app/sunset", group: "Manage" },
    { id: "engine-room", label: "Engine Room", href: "/app/engine-room", group: "Manage" },
    { id: "recovery-vault", label: "Recovery Vault", href: "/app/recovery-vault", group: "Manage" },
    { id: "account", label: "Account", href: "/app/account", group: "You" },
  ]);
});

test("an unknown role gets nothing", () => {
  assert.deepEqual(navFor(""), []);
  assert.equal(resolve("/app/", "").status, "denied");
});

test("resolve tells the shell what to show", () => {
  assert.equal(resolve("/app/feeds/abc", LISTENER).status, "ok");
  assert.deepEqual(resolve("/app/feeds/abc/settings", LISTENER), {
    status: "denied",
    route: ROUTES.find((r) => r.name === "feed-settings"),
    params: { feedId: "abc" },
  });
  assert.equal(resolve("/app/feeds/abc/settings", ADMINISTRATOR).status, "ok");
  assert.deepEqual(resolve("/app/nope", ADMINISTRATOR), { status: "not-found", route: null, params: {} });
});

test("a page below a section keeps that section current", () => {
  const sectionOf = (path) => section(match(path).route);
  assert.equal(sectionOf("/app/"), "library");
  assert.equal(sectionOf("/app/feeds/abc"), "library");
  assert.equal(sectionOf("/app/feeds/abc/episodes/e1"), "library");
  assert.equal(sectionOf("/app/feeds/abc/settings"), "library");
  assert.equal(sectionOf("/app/feeds/new"), "add-feed");
  assert.equal(sectionOf("/app/account"), "account");
  assert.equal(sectionOf("/app/publishing/abc"), "publishing", "a feed's studio sits under the Publishing Studio entry");
});

test("the studio of a feed is administrator-only and is not a navigation entry of its own", () => {
  assert.equal(named("/app/publishing/news.daily"), "publishing-feed");
  assert.deepEqual(match("/app/publishing/a%2Fb").params, { feedId: "a/b" });
  assert.equal(resolve("/app/publishing/abc", LISTENER).status, "denied");
  assert.equal(resolve("/app/publishing/abc", ADMINISTRATOR).status, "ok");
  assert.equal(navFor(LISTENER).some((item) => item.id.startsWith("publishing")), false);
  assert.equal(navFor(ADMINISTRATOR).filter((item) => item.id.startsWith("publishing")).length, 1);
});

test("the table is well formed", () => {
  const names = new Set();
  for (const route of ROUTES) {
    assert.ok(!names.has(route.name), `duplicate ${route.name}`);
    names.add(route.name);
    assert.ok(route.pattern.startsWith("/app/"), route.name);
    assert.ok(route.roles.length > 0, route.name);
    if (route.nav) assert.ok(!route.pattern.includes(":"), `${route.name}: a navigation item takes no params`);
    if (route.parent) assert.ok(ROUTES.some((r) => r.name === route.parent), `${route.name}: unknown parent`);
  }
});

test("the Shared states page is for administrators and stays out of the navigation", () => {
  assert.equal(resolve("/app/states", ADMINISTRATOR).status, "ok");
  assert.equal(resolve("/app/states", LISTENER).status, "denied");
  assert.equal(navFor(ADMINISTRATOR).some((item) => item.id === "states"), false);
});

test("first-run setup is in the navigation only while it is pending, and only for administrators", () => {
  const setupItem = { id: "setup", label: "First-run setup", href: "/app/setup", group: "Manage" };
  assert.deepEqual(
    navFor(ADMINISTRATOR, { setup: true }).find((item) => item.id === "setup"),
    setupItem,
  );
  assert.equal(navFor(LISTENER, { setup: true }).some((item) => item.id === "setup"), false);
  assert.equal(resolve("/app/setup", ADMINISTRATOR).status, "ok", "the address works after setup too");
  assert.equal(resolve("/app/setup", LISTENER).status, "denied");
});

test("while setup is pending an administrator opening the Library starts at setup", () => {
  assert.equal(firstPath({ setup: true, role: ADMINISTRATOR }, "/app/"), "/app/setup");
  assert.equal(firstPath({ setup: true, role: ADMINISTRATOR }, "/app/feeds/abc"), null, "a deep link is followed");
  assert.equal(firstPath({ setup: true, role: ADMINISTRATOR }, "/app/setup"), null);
  assert.equal(firstPath({ setup: true, role: LISTENER }, "/app/"), null);
  assert.equal(firstPath({ setup: false, role: ADMINISTRATOR }, "/app/"), null);
});
