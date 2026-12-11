// The new interface's entry point: finds out who is signed in, builds the shell around them, and
// hands the stage to the router. Every workspace is a placeholder until its own ticket (P4-6).
import { h } from "./components/base.js";
import "./components/app-shell.js";
import "./components/section-nav.js";
import "./components/account-menu.js";
import "./components/empty-state.js";
import "./components/skeleton.js";
import { errorDetails } from "./components/error-panel.js";
import { href, navFor, section } from "./routes.js";
import { createRouter } from "./router.js";

const SIGN_IN = "/login.html";
const ROLE_LABELS = { administrator: "Administrator", listener: "Listener" };
const PARAM_LABELS = { feedId: "Feed ID", episodeId: "Episode ID" };

const shell = document.querySelector("ps-app-shell");

async function main() {
  shell.stage.replaceChildren(h("ps-skeleton", { label: "Loading" }));
  let response;
  try {
    response = await fetch("/api/me", { headers: { Accept: "application/json" }, credentials: "same-origin" });
  } catch {
    showError({ message: "Podsync could not be reached.", correlationId: "" });
    return;
  }
  if (response.status === 401) {
    window.location.assign(`${SIGN_IN}?next=${encodeURIComponent(window.location.pathname + window.location.search)}`);
    return;
  }
  const body = await response.json().catch(() => null);
  if (!response.ok) {
    showError(errorDetails(body));
    return;
  }
  build(body);
}

function showError({ message, correlationId }) {
  const panel = h("ps-error-panel", { message, "correlation-id": correlationId, retryable: true });
  panel.addEventListener("ps-retry", () => window.location.reload());
  shell.stage.replaceChildren(h("div", { class: "ps-page" }, panel));
}

function build(me) {
  const menu = h("ps-account-menu", { name: me.user, "user-role": ROLE_LABELS[me.role] ?? me.role });
  menu.addEventListener("ps-sign-out", signOut);
  shell.topBar.replaceChildren(menu);

  const nav = h("ps-section-nav", { label: "Sections" });
  nav.items = navFor(me.role);
  shell.sidebar.replaceChildren(nav);

  const router = createRouter({
    role: me.role,
    render: (state) => {
      nav.current = state.route ? section(state.route) : "";
      const view = viewFor(state);
      document.title = `${view.title} · Podsync`;
      shell.stage.replaceChildren(view.page);
      shell.stage.scrollTop = 0;
      return { heading: view.heading };
    },
  });
  shell.stage.addEventListener("ps-action", () => router.navigate(href("library")));
  router.start();
}

// viewFor draws the placeholder for a state: the workspace's title and the IDs it was opened
// with, or why there is nothing to show.
function viewFor({ status, route, params }) {
  if (status === "not-found") {
    return page("Page not found", null, "There is nothing at this address in Podsync.");
  }
  if (status === "denied") {
    return page("Not available", null, `Your account cannot use ${route.title}.`);
  }
  const facts = Object.entries(params).map(([name, value]) => [h("dt", {}, PARAM_LABELS[name] ?? name), h("dd", {}, value)]);
  return page(route.title, facts.length > 0 && h("dl", { class: "ps-page-facts" }, facts), null);
}

function page(title, facts, problem) {
  const heading = h("h1", { tabindex: "-1" }, title);
  const note = problem
    ? h("ps-empty-state", { heading: "Nothing to show", message: problem, action: "Go to the Library" })
    : h("ps-empty-state", { heading: "Coming soon", message: `The ${title} workspace arrives in a later update.` });
  return { title, heading, page: h("div", { class: "ps-page" }, heading, facts, note) };
}

async function signOut() {
  try {
    await fetch("/api/v1/session", { method: "DELETE", credentials: "same-origin", headers: { "X-Podsync-Admin": "1" } });
  } finally {
    window.location.assign(SIGN_IN);
  }
}

main();
