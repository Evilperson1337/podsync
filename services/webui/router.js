import { resolve } from "./routes.js";

// Everything the router handles lives under this path. Other paths are left to the browser.
const PREFIX = "/app/";

// createRouter keeps the stage in step with the address bar using the browser history API.
//
// render(state) draws the stage for a state of
//   { status: "ok" | "denied" | "not-found", route, params, path, draft }
// and returns the view it drew: { heading, draft() }, both optional. After a navigation the router
// moves focus to view.heading. Before leaving a view it asks view.draft() for anything worth
// keeping, and hands that back as state.draft when the same path is shown again, for example after
// Back. A denied view is presentation only: the server checks every request itself.
//
// Drafts are kept in memory for the life of the page and never stored. Which drafts are eligible,
// and which are too sensitive to keep at all, is decided with the shared state contract (P4-3).
//
// window is injectable so tests can pass a fake history; it needs location, history,
// addEventListener for popstate, and document for clicks and ps-navigate events.
export function createRouter({ role, render, window: win = globalThis.window }) {
  const drafts = new Map();
  let current = null; // { path, view }

  const here = () => win.location.pathname + win.location.search;

  function show({ focus }) {
    const path = here();
    if (current) {
      const draft = current.view.draft?.();
      if (draft === undefined || draft === null) drafts.delete(current.path);
      else drafts.set(current.path, draft);
    }
    const view = render({ ...resolve(win.location.pathname, role), path, draft: drafts.get(path) ?? null }) ?? {};
    current = { path, view };
    if (focus) view.heading?.focus();
  }

  // navigate shows an app path as a new history entry. A path outside the app is a full load.
  function navigate(to) {
    const url = new URL(to, win.location.href);
    if (url.origin !== win.location.origin || !url.pathname.startsWith(PREFIX)) {
      win.location.assign(url.href);
      return;
    }
    if (url.pathname + url.search === current?.path) return;
    win.history.pushState(null, "", url.pathname + url.search + url.hash);
    show({ focus: true });
  }

  function onPopState() {
    // Following an in-page #anchor adds an entry for the same path; there is nothing to redraw.
    if (here() !== current?.path) show({ focus: true });
  }

  function onNavigate(event) {
    if (event.detail?.href) navigate(event.detail.href);
  }

  // onClick takes over plain clicks on links to app paths. Modified clicks, other buttons, links
  // that open elsewhere or download, links off the app, and in-page anchors stay with the browser.
  function onClick(event) {
    if (event.defaultPrevented || event.button !== 0) return;
    if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
    const link = event.target?.closest?.("a[href]");
    if (!link || link.hasAttribute("download")) return;
    const target = link.getAttribute("target");
    if (target && target !== "_self") return;
    const url = new URL(link.getAttribute("href"), win.location.href);
    if (url.origin !== win.location.origin || !url.pathname.startsWith(PREFIX)) return;
    if (url.hash && url.pathname === win.location.pathname && url.search === win.location.search) return;
    event.preventDefault();
    navigate(url.href);
  }

  return {
    start() {
      win.addEventListener("popstate", onPopState);
      win.document.addEventListener("click", onClick);
      win.document.addEventListener("ps-navigate", onNavigate);
      show({ focus: false });
    },
    stop() {
      win.removeEventListener("popstate", onPopState);
      win.document.removeEventListener("click", onClick);
      win.document.removeEventListener("ps-navigate", onNavigate);
    },
    navigate,
  };
}
