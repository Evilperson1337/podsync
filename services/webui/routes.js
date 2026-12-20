// The route table of the new interface: every workspace, its path, and which roles may use it.
// Navigation, links and the router all read this one table. Paths name feeds and episodes by their
// stable IDs, never by a position in a list.
//
// Hiding a route is presentation only. The server checks every request itself.

export const ADMINISTRATOR = "administrator";
export const LISTENER = "listener";
const EVERYONE = [ADMINISTRATOR, LISTENER];
const ADMINISTRATORS = [ADMINISTRATOR];

// Each route: name (stable, used by href), pattern (":param" segments), title, roles that may use
// it, nav (shown in the section navigation; with only: "setup", only while first-run setup is
// pending) and parent (the route it sits under, for the section that stays highlighted).
export const ROUTES = [
  {
    name: "library",
    pattern: "/app/",
    title: "Library",
    roles: EVERYONE,
    nav: { label: "Library", group: "Listen" },
  },
  {
    name: "feed",
    pattern: "/app/feeds/:feedId",
    title: "Podcast details",
    roles: EVERYONE,
    parent: "library",
  },
  {
    name: "episode",
    pattern: "/app/feeds/:feedId/episodes/:episodeId",
    title: "Episode details",
    roles: EVERYONE,
    parent: "feed",
  },
  {
    name: "add-feed",
    pattern: "/app/feeds/new",
    title: "Add feed",
    roles: ADMINISTRATORS,
    nav: { label: "Add feed", group: "Manage" },
  },
  {
    name: "feed-settings",
    pattern: "/app/feeds/:feedId/settings",
    title: "Feed configuration",
    roles: ADMINISTRATORS,
    parent: "feed",
  },
  {
    // First-run setup. The address works at any time; while setup is pending it is in the
    // navigation, and the shell opens it first (firstPath).
    name: "setup",
    pattern: "/app/setup",
    title: "First-run setup",
    roles: ADMINISTRATORS,
    nav: { label: "First-run setup", group: "Manage", only: "setup" },
  },
  {
    name: "publishing",
    pattern: "/app/publishing",
    title: "Publishing Studio",
    roles: ADMINISTRATORS,
    nav: { label: "Publishing Studio", group: "Manage" },
  },
  {
    name: "publishing-feed",
    pattern: "/app/publishing/:feedId",
    title: "Publishing Studio",
    roles: ADMINISTRATORS,
    parent: "publishing",
  },
  {
    name: "metadata-review",
    pattern: "/app/metadata-review",
    title: "Metadata Review Studio",
    roles: ADMINISTRATORS,
    nav: { label: "Metadata Review", group: "Manage" },
  },
  {
    name: "ledger",
    pattern: "/app/ledger",
    title: "Episode Ledger",
    roles: ADMINISTRATORS,
    nav: { label: "Episode Ledger", group: "Manage" },
  },
  {
    name: "media-archive",
    pattern: "/app/media-archive",
    title: "Media Archive",
    roles: ADMINISTRATORS,
    nav: { label: "Media Archive", group: "Manage" },
  },
  {
    name: "publication-inspector",
    pattern: "/app/publication-inspector",
    title: "Publication Inspector",
    roles: ADMINISTRATORS,
    nav: { label: "Publication Inspector", group: "Manage" },
  },
  {
    name: "signal-desk",
    pattern: "/app/signals",
    title: "Signal Desk",
    roles: ADMINISTRATORS,
    nav: { label: "Signal Desk", group: "Manage" },
  },
  {
    name: "sunset-desk",
    pattern: "/app/sunset",
    title: "Sunset Desk",
    roles: ADMINISTRATORS,
    nav: { label: "Sunset Desk", group: "Manage" },
  },
  {
    name: "engine-room",
    pattern: "/app/engine-room",
    title: "Engine Room",
    roles: ADMINISTRATORS,
    nav: { label: "Engine Room", group: "Manage" },
  },
  {
    name: "recovery-vault",
    pattern: "/app/recovery-vault",
    title: "Recovery Vault",
    roles: ADMINISTRATORS,
    nav: { label: "Recovery Vault", group: "Manage" },
  },
  {
    name: "publication-feed",
    pattern: "/app/publication-inspector/:feedId",
    title: "Publication Inspector",
    roles: ADMINISTRATORS,
    parent: "publication-inspector",
  },
  {
    name: "publication-opml",
    pattern: "/app/publication-inspector/opml",
    title: "Publication Inspector",
    roles: ADMINISTRATORS,
    parent: "publication-inspector",
  },
  {
    name: "ledger-feed",
    pattern: "/app/ledger/:feedId",
    title: "Episode Ledger",
    roles: ADMINISTRATORS,
    parent: "ledger",
  },
  {
    name: "metadata-review-feed",
    pattern: "/app/metadata-review/:feedId",
    title: "Metadata Review Studio",
    roles: ADMINISTRATORS,
    parent: "metadata-review",
  },
  {
    name: "metadata-review-episode",
    pattern: "/app/metadata-review/:feedId/episodes/:episodeId",
    title: "Metadata Review Studio",
    roles: ADMINISTRATORS,
    parent: "metadata-review",
  },
  {
    name: "account",
    pattern: "/app/account",
    title: "Account",
    roles: EVERYONE,
    nav: { label: "Account", group: "You" },
  },
  {
    // Every shared state drawn from example values, for checking them in a browser. Not in the
    // navigation.
    name: "states",
    pattern: "/app/states",
    title: "Shared states",
    roles: ADMINISTRATORS,
  },
];

const segments = (path) => path.split("/").filter(Boolean);

// Each pattern split once into segments: a param is {param: name}, a literal is a string.
const compiled = ROUTES.map((route) => ({
  route,
  parts: segments(route.pattern).map((part) => (part.startsWith(":") ? { param: part.slice(1) } : part)),
}));

// match finds the route for a path (the encoded pathname, as location.pathname gives it) and its
// decoded params, or null. When two routes match, the one with a literal segment where the other
// has a param wins, so /app/feeds/new is Add feed and not a feed whose ID is "new".
export function match(path) {
  const given = segments(path);
  let best = null;
  for (const { route, parts } of compiled) {
    if (parts.length !== given.length) continue;
    const params = {};
    const fits = parts.every((part, i) => {
      if (typeof part === "string") return part === given[i];
      const value = decode(given[i]);
      if (value === null) return false;
      params[part.param] = value;
      return true;
    });
    if (fits && (!best || moreLiteral(parts, best.parts))) best = { route, params, parts };
  }
  return best && { route: best.route, params: best.params };
}

function decode(segment) {
  try {
    return decodeURIComponent(segment);
  } catch {
    return null;
  }
}

// moreLiteral reports whether a has a literal at the first position where a and b differ in kind.
function moreLiteral(a, b) {
  for (let i = 0; i < a.length; i++) {
    const literalA = typeof a[i] === "string";
    if (literalA !== (typeof b[i] === "string")) return literalA;
  }
  return false;
}

// Every literal segment in the table. A param spelled like one would read as the literal.
const literals = new Set(compiled.flatMap(({ parts }) => parts.filter((part) => typeof part === "string")));

// href builds the path of a route, encoding every param so that match gives it back unchanged:
// - a dot is encoded too, because the server serves the shell only when the last segment has no
//   file extension, and an ID such as "news.daily" must not look like one;
// - a param spelled like a literal segment has its first character encoded, so a feed whose ID is
//   "new" is not read as Add feed.
export function href(name, params = {}) {
  const route = byName(name);
  return route.pattern.replace(/:([A-Za-z]+)/g, (_, param) => {
    const value = params[param];
    if (value === undefined || value === null || value === "") throw new Error(`href ${name}: missing ${param}`);
    const encoded = encodeURIComponent(String(value)).replaceAll(".", "%2E");
    return literals.has(encoded) ? percent(encoded[0]) + encoded.slice(1) : encoded;
  });
}

const percent = (char) => "%" + char.charCodeAt(0).toString(16).toUpperCase().padStart(2, "0");

function byName(name) {
  const route = ROUTES.find((r) => r.name === name);
  if (!route) throw new Error(`no route named ${name}`);
  return route;
}

// allowed reports whether a role may use a route.
export function allowed(route, role) {
  return route.roles.includes(role);
}

// navFor lists the sections a role may use, as ps-section-nav items. setup says first-run setup is
// pending (/api/me "setup").
export function navFor(role, { setup = false } = {}) {
  const shown = (nav) => nav && (nav.only !== "setup" || setup);
  return ROUTES.filter((route) => shown(route.nav) && allowed(route, role)).map((route) => ({
    id: route.name,
    label: route.nav.label,
    href: route.pattern,
    group: route.nav.group,
  }));
}

// section is the name of the navigation item to mark current for a route: the route itself when it
// is in the navigation, else the nearest parent that is.
export function section(route) {
  for (let r = route; r; r = r.parent && byName(r.parent)) {
    if (r.nav) return r.name;
  }
  return "";
}

// resolve is what the shell shows for a path and role: the route ("ok"), a refusal ("denied") for a
// route the role may not use, or "not-found".
export function resolve(path, role) {
  const found = match(path);
  if (!found) return { status: "not-found", route: null, params: {} };
  return { status: allowed(found.route, role) ? "ok" : "denied", ...found };
}

// firstPath is where the shell sends a page load before drawing it, or null to stay. While
// first-run setup is pending, an administrator who opens the Library, the app's front door, starts
// at setup instead, as the old interface did. Any other address is followed as it is, so a deep
// link still works.
export function firstPath({ setup, role }, pathname) {
  return setup && role === ADMINISTRATOR && pathname === byName("library").pattern ? byName("setup").pattern : null;
}
