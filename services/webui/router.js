import { createDrafts } from "./drafts.js";
import { resolve } from "./routes.js";

// Everything the router handles lives under this path. Other paths are left to the browser.
const PREFIX = "/app/";

// createRouter keeps the stage in step with the address bar using the browser history API.
//
// render(state) draws the stage for a state of
//   { status: "ok" | "denied" | "not-found", route, params, path, draft }
// and returns the view it drew: { heading, draft(), unmount() }, all optional. After a navigation
// the router moves focus to view.heading. Before leaving a view, and when it stops, it offers
// view.draft() to the draft policy (drafts.js), and hands the kept value back as state.draft when
// the same path is shown again, for example after Back; then it calls view.unmount(), so the view
// can drop its listeners. A denied view is presentation only: the server checks every request
// itself.
//
// window is injectable so tests can pass a fake history; it needs location, history,
// addEventListener for popstate, and document for clicks and ps-navigate events.
export function createRouter({ role, render, drafts = createDrafts(), window: win = globalThis.window }) {
  let current = null; // { path, view }

  const here = () => win.location.pathname + win.location.search;

  // leave offers the current view's draft to the policy and unmounts it.
  function leave() {
    if (!current) return;
    drafts.keep(current.path, current.view.draft?.());
    current.view.unmount?.();
  }

  function show({ focus }) {
    const path = here();
    leave();
    const view = render({ ...resolve(win.location.pathname, role), path, draft: drafts.get(path) }) ?? {};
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

  // replace changes the query string of the current view in place, as a view keeps its own state
  // (search text, filters) in the address. It adds no history entry and redraws nothing.
  function replace(search) {
    const url = new URL(win.location.href);
    url.search = search;
    win.history.replaceState(null, "", url.pathname + url.search + url.hash);
    if (current) current.path = here();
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
    // stop detaches the router and keeps the current view's draft, as leaving it would.
    stop() {
      leave();
      current = null;
      win.removeEventListener("popstate", onPopState);
      win.document.removeEventListener("click", onClick);
      win.document.removeEventListener("ps-navigate", onNavigate);
    },
    navigate,
    replace,
  };
}
