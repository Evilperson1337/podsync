// The new interface's entry point: finds out who is signed in, builds the shell around them, and
// hands the stage to the router. Workspaces follow docs/ui/workspaces.md; those not built yet are
// placeholders until their own ticket (P4-6).
//
// States are drawn by the central renderer (state-view.js), never here. When any request answers
// 401 the session ends: protected content is cleared, the expired-session state takes the stage,
// and drafts are held out of sight until the same account signs in again.
import { h } from "./components/base.js";
import "./components/app-shell.js";
import "./components/section-nav.js";
import "./components/account-menu.js";
import "./components/empty-state.js";
import "./components/player.js";
import { ADMINISTRATOR, href, navFor, section } from "./routes.js";
import { createRouter } from "./router.js";
import { createDrafts } from "./drafts.js";
import { createApi } from "./api.js";
import { fromOutcome, stateOf } from "./states.js";
import { createStateView } from "./state-view.js";
import { statesPage } from "./states-page.js";
import { createOperations } from "./operations.js";
import { createPlayback } from "./playback.js";
import { playAction } from "./episode-play.js";
import { createFeeds } from "./feeds.js";
import { mountLibrary } from "./library.js";

const SIGN_IN = "/login.html";
const ROLE_LABELS = { administrator: "Administrator", listener: "Listener" };
const PARAM_LABELS = { feedId: "Feed ID", episodeId: "Episode ID" };

const shell = document.querySelector("ps-app-shell");
const states = createStateView({ shell });
const drafts = createDrafts();
const api = createApi({ onUnauthorized: () => expire() });
const operations = createOperations({ api, view: states });
const feeds = createFeeds({ api });

// The one player, made once in the shell's player region, which navigation never touches.
const player = h("ps-player");
shell.player.append(player);
const playback = createPlayback({ player, api, view: states });
// Close hides the player and the button with it, so focus goes back to the page.
player.addEventListener("ps-close", () => shell.stage.focus());

// The signed-in session: who, and the router showing their workspaces. null when signed out.
let session = null;

async function main() {
  states.render(stateOf("loading"));
  const outcome = await api.request("/api/me");
  if (outcome.status === 401) {
    // Not signed in when the page loads: go to sign-in once, and come back here afterwards.
    window.location.assign(`${SIGN_IN}?next=${encodeURIComponent(window.location.pathname + window.location.search)}`);
    return;
  }
  // With nothing loaded yet there is no stale data to keep showing, so a lost connection is a
  // failure here rather than the offline banner.
  const state = outcome.status === 0 ? stateOf("failure", { message: "Podsync could not be reached.", retryable: true }) : fromOutcome(outcome);
  if (state) {
    states.render(state, { onAction: () => window.location.reload() });
    return;
  }
  build(outcome.body);
}

function build(me) {
  session?.router.stop();
  drafts.signIn(me.user);

  const menu = h("ps-account-menu", { name: me.user, "user-role": ROLE_LABELS[me.role] ?? me.role });
  menu.addEventListener("ps-sign-out", signOut);
  shell.topBar.replaceChildren(menu);

  const nav = h("ps-section-nav", { label: "Sections" });
  nav.items = navFor(me.role);
  shell.sidebar.replaceChildren(nav);

  const router = createRouter({
    role: me.role,
    drafts,
    render: (state) => {
      // The placeholder workspaces request nothing, so the shell confirms the session on every
      // route: a 401 ends it through onUnauthorized. Workspaces that load data (P4-6) make this
      // check redundant.
      api.request("/api/me");
      nav.current = state.route ? section(state.route) : "";
      nav.page = state.route?.title ?? "Page not found";
      shell.stage.scrollTop = 0;
      if (state.status === "denied") {
        document.title = `Permission denied · Podsync`;
        const message = `Your account cannot use ${state.route.title}. Signing in again will not change this.`;
        return states.render(stateOf("permission", { message }));
      }
      const view = viewFor(state, router);
      document.title = `${view.title} · Podsync`;
      shell.stage.replaceChildren(view.page);
      return { heading: view.heading, draft: view.draft, unmount: view.unmount };
    },
  });
  session = { me, router };
  router.start();
  operations.restore(me.user);
}

// expire ends the session after a 401: the current draft goes to the policy, everything protected
// is cleared, and the expired-session state takes the stage with focus on sign-in. It never
// redirects by itself. ps-session-expired on document tells anything else holding protected
// presentation (the player, playback.js) to stop and clear.
function expire() {
  if (!session) return;
  session.router.stop();
  session = null;
  operations.stop();
  drafts.expire();
  shell.topBar.replaceChildren();
  shell.sidebar.replaceChildren();
  document.title = "Session expired · Podsync";
  states.render(stateOf(drafts.held() ? "combined" : "auth"), { onAction: resume });
  document.dispatchEvent(new CustomEvent("ps-session-expired"));
}

// resume picks the session up again after the user signed in, here or in another tab. The same
// account gets its drafts back; another account gets none (drafts.js).
async function resume() {
  const outcome = await api.request("/api/me");
  if (outcome.ok && outcome.body) {
    build(outcome.body);
    states.announce(`Signed in as ${outcome.body.user}.`);
  } else if (outcome.status === 401) {
    states.announce("Still signed out. Sign in, then choose Continue.");
  } else {
    states.announce("Podsync could not be reached. Try again.");
  }
}

// viewFor draws a route's workspace, or the placeholder for one not built yet: the workspace's
// title and the IDs it was opened with, or the reason there is nothing to show. A view is
// {title, heading, page, draft?, unmount?} (docs/ui/workspaces.md).
function viewFor({ status, route, params, path }, router) {
  if (status === "not-found") {
    return page("Page not found", null, "There is nothing at this address in Podsync.", router);
  }
  if (route.name === "states") return statesPage({ states });
  if (route.name === "library") {
    const search = new URL(path, window.location.origin).search;
    return mountLibrary({ api, states, operations, feeds, role: session.me.role, search, replace: router.replace, navigate: router.navigate });
  }
  const facts = Object.entries(params).map(([name, value]) => [h("dt", {}, PARAM_LABELS[name] ?? name), h("dd", {}, value)]);
  let actions = null;
  if (route.name === "feed" && session?.me.role === ADMINISTRATOR) actions = updateNow(params.feedId);
  if (route.name === "episode") actions = playAction({ ...params, api, states, playback, feeds });
  return page(route.title, facts.length > 0 && h("dl", { class: "ps-page-facts" }, facts), null, router, actions);
}

function page(title, facts, problem, router, actions = null) {
  const heading = h("h1", { tabindex: "-1" }, title);
  const note = problem
    ? h("ps-empty-state", { heading: "Nothing to show", message: problem, action: "Go to the Library", "onps-action": () => router.navigate(href("library")) })
    : h("ps-empty-state", { heading: "Coming soon", message: `The ${title} workspace arrives in a later update.` });
  return { title, heading, page: h("div", { class: "ps-page" }, heading, facts, actions, note) };
}

// updateNow is the Podcast details action that asks the server to update a feed now. The server
// answers 202: the update is accepted, and the operation center follows it to its end. Asking
// again is safe (the server follows an update already under way), so a failed update offers Retry.
function updateNow(feedId) {
  const result = h("div", { class: "ps-page-result" });
  const label = `Update ${feedId}`;
  const retry = { method: "POST", path: `/api/feeds/${encodeURIComponent(feedId)}/update` };
  async function request() {
    button.disabled = true;
    const outcome = await api.request(retry.path, { method: retry.method });
    button.disabled = false;
    const state = fromOutcome(outcome);
    if (state?.kind === "progress" && state.operationId) {
      result.replaceChildren();
      operations.track(state.operationId, label, { retry });
    } else if (state) {
      states.render(state, { host: result });
    }
  }
  const button = h("button", { type: "button", onclick: request }, "Update now");
  return h("div", { class: "ps-page-actions" }, button, result);
}

async function signOut() {
  playback.stop();
  await api.request("/api/v1/session", { method: "DELETE" });
  window.location.assign(SIGN_IN);
}

main();
